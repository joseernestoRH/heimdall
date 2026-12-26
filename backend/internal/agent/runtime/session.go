package runtime

import (
	"context"
	"errors"
	"io"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

var (
	errRenew     = errors.New("renew certificate")
	errSaturated = errors.New("agent job queue full")
	aliasPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Stream is one bidirectional Agents connection.
type Stream interface {
	Send(*agentv1.AgentFrame) error
	Recv() (*agentv1.ServerFrame, error)
}

// Checker runs one local private check. The alias is an opaque policy key.
type Checker interface {
	Check(ctx context.Context, alias string, timeout time.Duration) check.Result
}

// Options tunes one stream session.
type Options struct {
	Heartbeat   time.Duration
	Workers     int
	ShouldRenew func() bool
	// Stop aborts the stream so Recv unblocks. It must be safe to call more than once.
	Stop func()
}

// ServeSession heartbeats, runs at most MaxWorkers checks, and replays unacknowledged results.
// healthy is true after a heartbeat or a server frame. errRenew asks the caller to renew and reconnect.
func ServeSession(connCtx, checkCtx context.Context, stream Stream, checker Checker, pending *Pending, opt Options) (healthy bool, err error) {
	if stream == nil || checker == nil {
		return false, errors.New("agent session is not configured")
	}
	if connCtx == nil {
		connCtx = context.Background()
	}
	if checkCtx == nil {
		checkCtx = connCtx
	}
	if pending == nil {
		pending = NewPending()
	}
	workers := opt.Workers
	if workers <= 0 || workers > MaxWorkers {
		workers = MaxWorkers
	}
	interval := opt.Heartbeat
	if interval <= 0 {
		interval = HeartbeatEvery
	}
	stop := opt.Stop
	if stop == nil {
		stop = func() {}
	}

	var sendMu sync.Mutex
	send := func(frame *agentv1.AgentFrame) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		return stream.Send(frame)
	}

	var (
		busy       atomic.Int32
		queued     atomic.Int32
		healthyBit atomic.Bool
		once       sync.Once
		sessErr    error
	)
	fail := func(err error) {
		if err == nil {
			return
		}
		once.Do(func() {
			sessErr = err
			stop()
		})
	}

	jobs := make(chan *agentv1.Job, MaxPendingResults)
	var overflow atomic.Pointer[agentv1.Job]
	sessionDone := make(chan struct{})

	advertisedFree := func() int {
		free := workers - int(busy.Load()) - int(queued.Load())
		if overflow.Load() != nil {
			free--
		}
		if free < 0 {
			free = 0
		}
		room := MaxPendingResults - pending.Occupancy()
		if room < free {
			free = room
		}
		if free < 0 {
			free = 0
		}
		return free
	}

	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		beat := func() {
			if err := send(heartbeatFrame(uint32(advertisedFree()))); err != nil {
				fail(err)
				return
			}
			healthyBit.Store(true)
			if opt.ShouldRenew != nil && opt.ShouldRenew() {
				fail(errRenew)
			}
		}
		beat()
		for {
			select {
			case <-sessionDone:
				return
			case <-connCtx.Done():
				return
			case <-ticker.C:
				beat()
			}
		}
	}()

	var workerWG sync.WaitGroup
	for i := 0; i < workers; i++ {
		workerWG.Add(1)
		go func() {
			defer workerWG.Done()
			for job := range jobs {
				// Transfer queued → busy before running so advertised capacity never
				// briefly undercounts in-flight work between dequeue and start.
				busy.Add(1)
				queued.Add(-1)
				runJob(checkCtx, job, checker, pending, send, &busy, fail)
			}
		}()
	}

	for _, res := range pending.Snapshot() {
		if err := send(resultFrame(res)); err != nil {
			fail(err)
			break
		}
	}

	for {
		if err := pumpOverflow(jobs, &overflow, &queued); err != nil {
			fail(err)
			break
		}
		frame, err := stream.Recv()
		if err != nil {
			if !cleanRecv(err, connCtx) {
				fail(err)
			}
			break
		}
		if frame == nil {
			fail(errors.New("empty server frame"))
			break
		}
		stopLoop := false
		switch {
		case frame.GetJob() != nil:
			healthyBit.Store(true)
			switch err := acceptJob(jobs, &overflow, &queued, pending, frame.GetJob()); {
			case err == nil:
			case errors.Is(err, errSaturated):
				// Buffer full: refuse more work without tearing the session so reconnect can drain.
				_ = send(heartbeatFrame(0))
			default:
				fail(err)
				stopLoop = true
			}
		case frame.GetReceipt() != nil:
			healthyBit.Store(true)
			pending.Ack(frame.GetReceipt().GetId())
		default:
			fail(errors.New("empty server frame"))
			stopLoop = true
		}
		if stopLoop {
			break
		}
	}

	close(sessionDone)
	stop()
	if leftover := overflow.Swap(nil); leftover != nil {
		pending.ReleaseReserve()
	}
	close(jobs)
	workerWG.Wait()
	hbWG.Wait()
	if errors.Is(sessErr, errRenew) {
		return true, errRenew
	}
	if sessErr != nil && !errors.Is(connCtx.Err(), context.Canceled) {
		return healthyBit.Load(), sessErr
	}
	return healthyBit.Load(), nil
}

func cleanRecv(err error, ctx context.Context) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
}

func acceptJob(jobs chan *agentv1.Job, overflow *atomic.Pointer[agentv1.Job], queued *atomic.Int32, pending *Pending, job *agentv1.Job) error {
	if job == nil || job.GetId() == "" || job.GetFence() == "" {
		return errors.New("empty job")
	}
	if !pending.TryReserve() {
		return errSaturated
	}
	select {
	case jobs <- job:
		queued.Add(1)
		return nil
	default:
	}
	if overflow.CompareAndSwap(nil, job) {
		return nil
	}
	pending.ReleaseReserve()
	return errSaturated
}

func pumpOverflow(jobs chan *agentv1.Job, overflow *atomic.Pointer[agentv1.Job], queued *atomic.Int32) error {
	job := overflow.Load()
	if job == nil {
		return nil
	}
	select {
	case jobs <- job:
		if overflow.CompareAndSwap(job, nil) {
			queued.Add(1)
		}
	default:
	}
	return nil
}

func runJob(ctx context.Context, job *agentv1.Job, checker Checker, pending *Pending, send func(*agentv1.AgentFrame) error, busy *atomic.Int32, fail func(error)) {
	// Caller already incremented busy; always release on exit.
	defer busy.Add(-1)
	res := executeJob(ctx, checker, job)
	if err := pending.Add(ctx, res); err != nil {
		// Reserve was already held; Add consumes it when present. Drop the result rather than block reconnect.
		return
	}
	if err := send(resultFrame(res)); err != nil {
		fail(err)
	}
}

func executeJob(ctx context.Context, checker Checker, job *agentv1.Job) *agentv1.Result {
	if job == nil || !aliasPattern.MatchString(job.GetAlias()) {
		return forcedResult(job, check.ReasonPolicyDenied)
	}
	timeout := time.Duration(job.GetTimeoutSeconds()) * time.Second
	if timeout < time.Second || timeout > time.Minute {
		return forcedResult(job, check.ReasonPolicyDenied)
	}
	deadlineMS := job.GetDeadlineUnixMs()
	if deadlineMS <= 0 {
		return forcedResult(job, check.ReasonCanceled)
	}
	deadline := time.UnixMilli(deadlineMS)
	if !deadline.After(time.Now()) {
		return forcedResult(job, check.ReasonCanceled)
	}
	if remaining := time.Until(deadline); remaining < timeout {
		timeout = remaining
	}
	if timeout < time.Second {
		return forcedResult(job, check.ReasonCanceled)
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	got := checker.Check(checkCtx, job.GetAlias(), timeout)
	mapped, err := ToResult(job.GetId(), job.GetFence(), got)
	if err != nil {
		return forcedResult(job, check.ReasonPolicyDenied)
	}
	return mapped
}
