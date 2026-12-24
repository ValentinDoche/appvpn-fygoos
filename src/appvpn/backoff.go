package appvpn

import (
	"errors"
	"time"
)

// backoffDelays are the waits after each failed connection in a row; the last
// one is the ceiling.
var backoffDelays = [...]time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute}

// refusedLoginDelay is the wait after a refused password: a provider may lock an
// account that keeps failing.
const refusedLoginDelay = time.Hour

// backoff says how long to wait before the next connection attempt. The zero
// value is ready to use. It has no clock and no lock: the caller has both.
type backoff struct {
	step int // index in backoffDelays of the next wait
}

// next is the wait after an attempt that failed with err. Refused credentials
// go straight to the ceiling: trying again soon cannot help. A longer delay
// asked by the provider wins, up to maxRetryAfter. A refused password waits
// refusedLoginDelay.
func (b *backoff) next(err error) time.Duration {
	ceiling := len(backoffDelays) - 1
	if errors.Is(err, ErrBadCredentials) {
		b.step = ceiling
	}
	d := backoffDelays[b.step]
	if errors.Is(err, errLoginRefused) {
		d = refusedLoginDelay
	}
	b.step = min(b.step+1, ceiling)
	return max(d, min(retryAfter(err), maxRetryAfter))
}

// reset starts again from the shortest wait, after a success or a change made
// by the user.
func (b *backoff) reset() { b.step = 0 }
