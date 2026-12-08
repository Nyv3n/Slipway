package events

import (
	"math"
	"time"
)

// Policy is the retry policy of failed deliveries (research.md D7): delay 5 s·2^n with ±20 %
// jitter, capped at 30 min; a delivery fails for good once the nominal delays add up to MaxRetry.
type Policy struct {
	Base     time.Duration
	Cap      time.Duration
	Jitter   float64 // fraction, e.g. 0.2 for ±20 %
	MaxRetry time.Duration
}

// DefaultPolicy is used unless configured otherwise.
var DefaultPolicy = Policy{Base: 5 * time.Second, Cap: 30 * time.Minute, Jitter: 0.2, MaxRetry: 24 * time.Hour}

// nominal is the delay after the n-th failed attempt (n >= 1), before jitter.
func (p Policy) nominal(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	// Compare in float64 before converting: 2^n · base overflows time.Duration for large n.
	d := float64(p.Base) * math.Pow(2, float64(n-1))
	if d >= float64(p.Cap) {
		return p.Cap
	}
	return time.Duration(d)
}

// Delay returns the wait after the n-th failed attempt; r is a uniform random number in [0, 1).
func (p Policy) Delay(n int, r float64) time.Duration {
	d := float64(p.nominal(n))
	return time.Duration(d * (1 + p.Jitter*(2*r-1)))
}

// MaxAttempts is the number of attempts after which a delivery is given up: the first attempt whose
// preceding nominal delays add up to at least MaxRetry.
func (p Policy) MaxAttempts() int {
	var total time.Duration
	n := 1
	for total < p.MaxRetry && n < 10_000 {
		total += p.nominal(n)
		n++
	}
	return n
}
