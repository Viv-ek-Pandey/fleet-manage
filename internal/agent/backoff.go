package agent

import (
	"fmt"
	"math"
	"time"
)

const MinimumDelay = 100 * time.Millisecond

type RandomSource interface {
	Int63n(int64) int64
}

type Backoff struct {
	base    time.Duration
	max     time.Duration
	random  RandomSource
	attempt uint64
}

func NewBackoff(base, max time.Duration, random RandomSource) (*Backoff, error) {
	if base <= 0 {
		return nil, fmt.Errorf("backoff base must be positive")
	}
	if max < base {
		return nil, fmt.Errorf("backoff max must be greater than or equal to base")
	}
	if random == nil {
		return nil, fmt.Errorf("backoff random source is required")
	}
	return &Backoff{base: base, max: max, random: random}, nil
}

func (b *Backoff) Delay() time.Duration {
	limit := b.base
	for attempt := uint64(0); attempt < b.attempt && limit < b.max; attempt++ {
		if limit > b.max/2 {
			limit = b.max
		} else {
			limit *= 2
		}
	}
	if limit > b.max {
		limit = b.max
	}
	b.attempt++

	value := b.random.Int63n(int64(limit))
	if value < 0 {
		value = 0
	}
	if value >= int64(limit) {
		value = int64(limit) - 1
	}
	delay := time.Duration(value)
	if delay < MinimumDelay {
		return MinimumDelay
	}
	return delay
}

func (b *Backoff) Reset() {
	b.attempt = 0
}

func PollDelay(interval time.Duration, random RandomSource) (time.Duration, error) {
	if interval <= 0 {
		return 0, fmt.Errorf("poll interval must be positive")
	}
	if random == nil {
		return 0, fmt.Errorf("poll-delay random source is required")
	}
	window := int64(interval / 10)
	if window == 0 {
		if interval < MinimumDelay {
			return MinimumDelay, nil
		}
		return interval, nil
	}

	value := random.Int63n(2*window + 1)
	if value < 0 {
		value = 0
	}
	if value > 2*window {
		value = 2 * window
	}
	offset := value - window
	delay := int64(interval)
	if offset > 0 && delay > math.MaxInt64-offset {
		delay = math.MaxInt64
	} else {
		delay += offset
	}
	if delay < int64(MinimumDelay) {
		delay = int64(MinimumDelay)
	}
	return time.Duration(delay), nil
}
