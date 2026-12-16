package agent

import (
	"math/rand"
	"testing"
	"time"
)

func TestBackoffBoundsGrowthCapAndReset(t *testing.T) {
	random := rand.New(rand.NewSource(42))
	backoff, err := NewBackoff(200*time.Millisecond, 2*time.Second, random)
	if err != nil {
		t.Fatal(err)
	}
	limits := []time.Duration{
		200 * time.Millisecond,
		400 * time.Millisecond,
		800 * time.Millisecond,
		1600 * time.Millisecond,
		2 * time.Second,
		2 * time.Second,
		2 * time.Second,
	}
	for index, limit := range limits {
		backoff.Reset()
		for range index {
			backoff.Delay()
		}
		delay := backoff.Delay()
		if delay < MinimumDelay || delay > limit {
			t.Fatalf("attempt %d delay %s outside [%s, %s]", index, delay, MinimumDelay, limit)
		}
	}
	for sample := 0; sample < 1000; sample++ {
		delay := backoff.Delay()
		if delay < MinimumDelay || delay > 2*time.Second {
			t.Fatalf("sample %d delay %s outside [%s, %s]", sample, delay, MinimumDelay, 2*time.Second)
		}
	}
	backoff.Reset()
	if reset := backoff.Delay(); reset > 200*time.Millisecond {
		t.Fatalf("Reset did not restore base cap: %s", reset)
	}

	maxRandom := fixedRandom{value: 1<<62 - 1}
	backoff, err = NewBackoff(time.Second, 4*time.Second, maxRandom)
	if err != nil {
		t.Fatal(err)
	}
	wantDelays := []time.Duration{
		time.Second - time.Nanosecond,
		2*time.Second - time.Nanosecond,
		4*time.Second - time.Nanosecond,
		4*time.Second - time.Nanosecond,
	}
	for index, want := range wantDelays {
		if got := backoff.Delay(); got != want {
			t.Fatalf("delay %d = %s, want %s", index, got, want)
		}
	}
	backoff.Reset()
	if reset := backoff.Delay(); reset > time.Second {
		t.Fatalf("Reset did not restore base cap: %s", reset)
	}
}

func TestBackoffFloor(t *testing.T) {
	backoff, err := NewBackoff(10*time.Millisecond, 50*time.Millisecond, fixedRandom{})
	if err != nil {
		t.Fatal(err)
	}
	if delay := backoff.Delay(); delay != MinimumDelay {
		t.Fatalf("delay = %s, want floor %s", delay, MinimumDelay)
	}
}

func TestPollDelayBoundsAndFloor(t *testing.T) {
	tests := []struct {
		name  string
		value int64
		want  time.Duration
	}{
		{name: "lower jitter bound", value: 0, want: 900 * time.Millisecond},
		{name: "upper jitter bound", value: int64(200 * time.Millisecond), want: 1100 * time.Millisecond},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			delay, err := PollDelay(time.Second, fixedRandom{value: test.value})
			if err != nil {
				t.Fatal(err)
			}
			if delay != test.want {
				t.Fatalf("delay = %s, want %s", delay, test.want)
			}
		})
	}
	delay, err := PollDelay(50*time.Millisecond, fixedRandom{})
	if err != nil {
		t.Fatal(err)
	}
	if delay != MinimumDelay {
		t.Fatalf("small interval delay = %s, want floor %s", delay, MinimumDelay)
	}
}

type fixedRandom struct {
	value int64
}

func (r fixedRandom) Int63n(int64) int64 {
	return r.value
}
