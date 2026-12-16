package agent

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"time"
)

type Sleeper interface {
	Wait(context.Context, time.Duration) error
}

type TimerSleeper struct{}

func (TimerSleeper) Wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type Dependencies struct {
	Config  Config
	Fetcher Fetcher
	Store   Store
	Logger  *slog.Logger
	Random  RandomSource
	Sleeper Sleeper
	Now     func() time.Time
}

func Run(ctx context.Context, deps Dependencies) error {
	if ctx == nil {
		return fmt.Errorf("agent context is required")
	}
	if deps.Logger == nil {
		return fmt.Errorf("agent logger is required")
	}
	if deps.Fetcher == nil {
		return fmt.Errorf("agent fetcher is required")
	}
	if deps.Store == nil {
		return fmt.Errorf("agent state store is required")
	}
	if deps.Random == nil {
		return fmt.Errorf("agent random source is required")
	}
	if deps.Sleeper == nil {
		return fmt.Errorf("agent sleeper is required")
	}
	if deps.Now == nil {
		return fmt.Errorf("agent clock is required")
	}
	if deps.Config.PollInterval <= 0 {
		return fmt.Errorf("poll interval must be positive")
	}
	backoff, err := NewBackoff(deps.Config.BackoffBase, deps.Config.BackoffMax, deps.Random)
	if err != nil {
		return err
	}

	var state *State
	loaded, found, err := deps.Store.Load(ctx, deps.Config.DeviceID)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		deps.Logger.Error("could not load agent state; bootstrapping from API", "device", deps.Config.DeviceID, "reason", err)
	} else if found {
		state = &loaded
		deps.Logger.Info("current config", "device", state.DeviceID, "version", state.Version)
	}
	if ctx.Err() != nil {
		return nil
	}

	var rejected *Rejected
	for {
		response := deps.Fetcher.Fetch(ctx, state, rejected)
		if ctx.Err() != nil {
			return nil
		}
		response.Now = deps.Now()
		decision := Evaluate(deps.Config.DeviceID, state, rejected, response)
		if decision.Kind == DecisionRejected && response.StatusCode == 200 && response.DeviceType == "" {
			decision = Decision{
				Kind:       DecisionTypeMismatch,
				DeviceID:   deps.Config.DeviceID,
				Reason:     "200 response is missing X-Device-Type",
				RetryAtMax: true,
			}
		}

		applyCtx := context.WithoutCancel(ctx)
		if err := Apply(applyCtx, deps.Store, deps.Logger, decision); err != nil {
			deps.Logger.Error("could not apply agent decision", "device", deps.Config.DeviceID, "reason", err)
			delay := backoff.Delay()
			if err := deps.Sleeper.Wait(ctx, delay); err != nil && ctx.Err() != nil {
				return nil
			}
			continue
		}

		switch decision.Kind {
		case DecisionApply:
			state = decision.NewState
			rejected = decision.Rejected
			backoff.Reset()
		case DecisionNotModified, DecisionRejected:
			rejected = decision.Rejected
			backoff.Reset()
		case DecisionRetryBackoff:
			deps.Logger.Warn("retrying config fetch", "device", deps.Config.DeviceID, "reason", decision.Reason)
			if err := deps.Sleeper.Wait(ctx, backoff.Delay()); err != nil && ctx.Err() != nil {
				return nil
			}
			continue
		case DecisionRetryMax, DecisionTypeMismatch:
			deps.Logger.Warn("retrying config fetch at maximum backoff", "device", deps.Config.DeviceID, "reason", decision.Reason)
			if err := deps.Sleeper.Wait(ctx, deps.Config.BackoffMax); err != nil && ctx.Err() != nil {
				return nil
			}
			continue
		default:
			return fmt.Errorf("unsupported agent decision %q", decision.Kind)
		}

		delay, err := PollDelay(deps.Config.PollInterval, deps.Random)
		if err != nil {
			return err
		}
		if deps.Config.Wait > 0 && delay > MinimumDelay {
			delay = MinimumDelay
		}
		if err := deps.Sleeper.Wait(ctx, delay); err != nil && ctx.Err() != nil {
			return nil
		}
	}
}

func NewRandomSource() RandomSource {
	return rand.New(rand.NewSource(time.Now().UnixNano()))
}
