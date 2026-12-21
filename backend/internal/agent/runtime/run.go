package runtime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"os"
	"time"

	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// Run enrolls when no identity is stored, then maintains the outbound stream
// until ctx is canceled. In-flight checks may continue for ShutdownGrace.
func Run(ctx context.Context, cfg Config, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	checker, err := loadChecker(cfg.PolicyPath)
	if err != nil {
		return err
	}
	roots, err := loadRoots(cfg.CAFile)
	if err != nil {
		return err
	}
	token := cfg.Token
	var bo Backoff
	pending := NewPending()
	notedToken := false
	for {
		if ctx.Err() != nil {
			return nil
		}
		cert, err := loadIdentity(cfg.IdentityDir)
		if errors.Is(err, os.ErrNotExist) {
			if token == "" {
				return errors.New("no identity and enrollment token unset (HEIMDALL_AGENT_TOKEN_FILE or HEIMDALL_AGENT_ENROLLMENT_TOKEN)")
			}
			if err := enroll(ctx, cfg.Server, roots, cfg.IdentityDir, token); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				delay := bo.Next(Jitter())
				logger.Warn("enrollment failed", "backoff", delay.String(), "err", err)
				if sleep(ctx, delay) != nil {
					return nil
				}
				continue
			}
			token = ""
			logger.Info("agent enrolled")
			bo.Reset()
			continue
		}
		if err != nil {
			return err
		}
		if token != "" && !notedToken {
			logger.Info("identity present; enrollment token ignored")
			notedToken = true
			token = ""
		}
		var renewFailed bool
		cert, renewFailed, err = maybeRenew(ctx, cfg, roots, cert, logger)
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if renewFailed {
			delay := bo.Next(Jitter())
			logger.Warn("certificate renewal failed", "backoff", delay.String())
			if sleep(ctx, delay) != nil {
				return nil
			}
			continue
		}
		delay, again := runSession(ctx, cfg, roots, cert, checker, pending, &bo, logger)
		if !again {
			return nil
		}
		if delay > 0 && sleep(ctx, delay) != nil {
			return nil
		}
	}
}

func maybeRenew(ctx context.Context, cfg Config, roots *x509.CertPool, cert tls.Certificate, logger *slog.Logger) (tls.Certificate, bool, error) {
	if cert.Leaf == nil || !ShouldRenew(cert.Leaf, cfg.RenewThreshold, time.Now()) {
		return cert, false, nil
	}
	if err := renew(ctx, cfg.Server, roots, cfg.IdentityDir, cert); err != nil {
		if ctx.Err() != nil {
			return cert, false, nil
		}
		if !time.Now().Before(cert.Leaf.NotAfter) {
			return tls.Certificate{}, false, errors.New("agent certificate expired")
		}
		return cert, true, nil
	}
	loaded, err := loadIdentity(cfg.IdentityDir)
	if err != nil {
		return tls.Certificate{}, false, err
	}
	logger.Info("agent certificate renewed")
	return loaded, false, nil
}

func runSession(ctx context.Context, cfg Config, roots *x509.CertPool, cert tls.Certificate, checker Checker, pending *Pending, bo *Backoff, logger *slog.Logger) (time.Duration, bool) {
	streamCtx, streamCancel := context.WithCancel(ctx)
	defer streamCancel()
	conn, err := dial(streamCtx, cfg.Server, roots, &cert)
	if err != nil {
		if ctx.Err() != nil {
			return 0, false
		}
		delay := bo.Next(Jitter())
		logger.Warn("agent dial failed", "backoff", delay.String())
		return delay, true
	}
	defer conn.Close()
	client := agentv1.NewAgentsClient(conn)
	stream, err := client.Connect(streamCtx)
	if err != nil {
		if ctx.Err() != nil {
			return 0, false
		}
		delay := bo.Next(Jitter())
		logger.Warn("agent connect failed", "backoff", delay.String())
		return delay, true
	}
	checkCtx, checkCancel := graceContext(ctx, ShutdownGrace)
	defer checkCancel()
	healthy, serr := ServeSession(streamCtx, checkCtx, stream, checker, pending, Options{
		Stop: streamCancel,
		ShouldRenew: func() bool {
			if cert.Leaf == nil {
				return false
			}
			return ShouldRenew(cert.Leaf, cfg.RenewThreshold, time.Now())
		},
	})
	if ctx.Err() != nil {
		return 0, false
	}
	if errors.Is(serr, errRenew) {
		bo.Reset()
		return 0, true
	}
	delay := AfterReconnect(bo, healthy, Jitter())
	logger.Warn("agent disconnected; reconnecting", "backoff", delay.String())
	return delay, true
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func graceContext(parent context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	go func() {
		select {
		case <-parent.Done():
			timer := time.NewTimer(grace)
			select {
			case <-timer.C:
				cancel()
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
			}
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}
