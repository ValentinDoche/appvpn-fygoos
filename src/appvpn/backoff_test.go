package appvpn

import (
	"fmt"
	"testing"
	"time"
)

func TestTheDelayGrowsToItsCeilingAndResets(t *testing.T) {
	var b backoff
	for round := range 2 {
		for i, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 5 * time.Minute, 5 * time.Minute} {
			if got := b.next(ErrProviderDown); got != want {
				t.Errorf("round %d, failure %d: wait %s, want %s", round, i+1, got, want)
			}
		}
		b.reset()
	}
}

func TestRefusedCredentialsWaitTheLongestDelay(t *testing.T) {
	var b backoff
	for range 2 {
		if got := b.next(fmt.Errorf("NordVPN: %w", ErrBadCredentials)); got != 5*time.Minute {
			t.Errorf("wait %s, want 5m", got)
		}
	}
	b.reset()
	if got := b.next(ErrProviderDown); got != 30*time.Second {
		t.Errorf("after a reset: wait %s, want 30s", got)
	}
}

func TestALongerRetryAfterWinsUpToItsMaximum(t *testing.T) {
	for after, want := range map[time.Duration]time.Duration{
		0:                30 * time.Second,
		10 * time.Second: 30 * time.Second,
		10 * time.Minute: 10 * time.Minute,
		24 * time.Hour:   15 * time.Minute,
	} {
		var b backoff
		if got := b.next(fmt.Errorf("NordVPN: %w", &rateLimitError{after})); got != want {
			t.Errorf("Retry-After %s: wait %s, want %s", after, got, want)
		}
		if got := b.next(ErrProviderDown); got != time.Minute {
			t.Errorf("after a Retry-After of %s: wait %s, want the usual second delay", after, got)
		}
	}
}

func TestARefusedPasswordIsTriedAgainOnceAnHour(t *testing.T) {
	var b backoff
	for range 3 {
		if got := b.next(fmt.Errorf("PIA: %w", errLoginRefused)); got != time.Hour {
			t.Errorf("wait %s, want 1h", got)
		}
	}
	if got := b.next(ErrProviderDown); got != 5*time.Minute {
		t.Errorf("another failure: wait %s, want 5m", got)
	}
}
