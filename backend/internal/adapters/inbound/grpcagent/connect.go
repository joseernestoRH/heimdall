package grpcagent

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// Connect runs one bidirectional session. A second registration for the same
// agent replaces this session. Revocation and loss of the peer disconnect it.
func (s *Server) Connect(stream grpc.BidiStreamingServer[agentv1.AgentFrame, agentv1.ServerFrame]) error {
	ctx := stream.Context()
	if err := requireVerifiedPeer(ctx); err != nil {
		return err
	}
	p, err := principalFromContext(ctx)
	if err != nil {
		return status.Error(codes.Unauthenticated, "missing client certificate")
	}
	if s.sess == nil {
		return status.Error(codes.Unavailable, "session unavailable")
	}
	now := s.now()
	if err := s.authorize(ctx, p, now); err != nil {
		s.disconnect(ctx, p.Key)
		return err
	}
	sessionID := uuid.NewString()
	if err := s.sess.Register(ctx, ports.AgentSession{
		Key: p.Key, SessionID: sessionID, Capacity: 0, LastBeat: now,
	}); err != nil {
		return status.Error(codes.Unavailable, "session unavailable")
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = s.sess.Unregister(cctx, p.Key, sessionID)
	}()

	var sendMu sync.Mutex
	send := func(frame *agentv1.ServerFrame) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		return stream.Send(frame)
	}

	errCh := make(chan error, 1)
	go func() {
		for {
			frame, err := stream.Recv()
			if err != nil {
				errCh <- err
				return
			}
			if err := ValidateAgentFrame(frame); err != nil {
				errCh <- err
				return
			}
			if err := s.handleFrame(ctx, send, p, sessionID, frame); err != nil {
				errCh <- err
				return
			}
		}
	}()

	ticker := time.NewTicker(agent.Heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil
			}
			return status.FromContextError(ctx.Err()).Err()
		case err := <-errCh:
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		case <-ticker.C:
			if err := s.deliverJobs(ctx, send, p, sessionID); err != nil {
				return err
			}
		}
	}
}

func (s *Server) handleFrame(ctx context.Context, send func(*agentv1.ServerFrame) error, p agent.Principal, sessionID string, frame *agentv1.AgentFrame) error {
	switch v := frame.Value.(type) {
	case *agentv1.AgentFrame_Heartbeat:
		capacity, err := normalizeCapacity(v.Heartbeat.GetCapacity())
		if err != nil {
			return err
		}
		now := s.now()
		if err := s.authorize(ctx, p, now); err != nil {
			s.disconnect(ctx, p.Key)
			return err
		}
		if err := s.sess.Heartbeat(ctx, p.Key, sessionID, capacity, now); err != nil {
			return status.Error(codes.Aborted, "session replaced")
		}
		return s.deliverJobs(ctx, send, p, sessionID)
	case *agentv1.AgentFrame_Result:
		return s.acceptResult(ctx, send, p, v.Result)
	default:
		return status.Error(codes.InvalidArgument, "empty frame")
	}
}

func (s *Server) acceptResult(ctx context.Context, send func(*agentv1.ServerFrame) error, p agent.Principal, res *agentv1.Result) error {
	if err := validateResult(res); err != nil {
		return err
	}
	now := s.now()
	if err := s.authorize(ctx, p, now); err != nil {
		s.disconnect(ctx, p.Key)
		return err
	}
	if s.replayAccepted(ctx, p, res) {
		return sendReceipt(send, res.GetId(), true)
	}
	if s.accept == nil {
		return status.Error(codes.Unavailable, "session unavailable")
	}
	accepted, err := s.accept.Execute(ctx, agents.AcceptResultInput{
		Principal: p,
		Report: agent.Report{
			ID:       res.GetId(),
			Fence:    res.GetFence(),
			Status:   int(res.GetStatusCode()),
			Duration: time.Duration(res.GetDurationMs()) * time.Millisecond,
			Reason:   check.FailureReason(res.GetReason()),
		},
	})
	if err != nil {
		if errors.Is(err, agent.ErrDenied) || errors.Is(err, agent.ErrInvalid) {
			return sendReceipt(send, res.GetId(), false)
		}
		s.logger.Warn("accept result failed", "job_id", res.GetId())
		return status.Error(codes.Unavailable, "result unavailable")
	}
	return sendReceipt(send, res.GetId(), accepted)
}

// replayAccepted acknowledges a duplicate result after the job is already
// completed with the same fence, including when the original deadline has passed.
func (s *Server) replayAccepted(ctx context.Context, p agent.Principal, res *agentv1.Result) bool {
	if s.jobs == nil || res == nil {
		return false
	}
	job, err := s.jobs.GetJob(ctx, res.GetId())
	if err != nil {
		return false
	}
	return job.OwnerID == p.Owner && job.Status == ports.RemoteJobCompleted && job.Fence == res.GetFence()
}

func (s *Server) deliverJobs(ctx context.Context, send func(*agentv1.ServerFrame) error, p agent.Principal, sessionID string) error {
	now := s.now()
	if err := s.authorize(ctx, p, now); err != nil {
		s.disconnect(ctx, p.Key)
		return err
	}
	sess, ok := s.sess.GetSession(ctx, p.Key)
	if !ok || sess.SessionID != sessionID {
		return status.Error(codes.Aborted, "session replaced")
	}
	if sess.Capacity <= 0 || s.jobs == nil {
		return nil
	}
	limit := sess.Capacity
	if limit > agent.Workers {
		limit = agent.Workers
	}
	jobs, err := s.jobs.ListDeliverable(ctx, p.Key, limit)
	if err != nil {
		s.logger.Warn("list deliverable jobs failed", "agent_id", p.ID)
		return nil
	}
	for _, job := range jobs {
		if !deliverable(job.Job, now) {
			s.logger.Warn("skip undeliverable job", "job_id", job.ID)
			continue
		}
		fence := uuid.NewString()
		leased, err := s.jobs.LeaseJob(ctx, p.Key, job.ID, fence, now)
		if err != nil {
			continue
		}
		payload, err := outboundJob(leased.Job, now)
		if err != nil {
			s.logger.Warn("skip undeliverable job", "job_id", job.ID)
			continue
		}
		if err := send(&agentv1.ServerFrame{Value: &agentv1.ServerFrame_Job{Job: payload}}); err != nil {
			return err
		}
	}
	return nil
}

func sendReceipt(send func(*agentv1.ServerFrame) error, id string, accepted bool) error {
	return send(&agentv1.ServerFrame{Value: &agentv1.ServerFrame_Receipt{
		Receipt: &agentv1.Receipt{Id: id, Accepted: accepted},
	}})
}
