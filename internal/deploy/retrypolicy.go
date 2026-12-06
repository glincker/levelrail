package deploy

import "time"

// RetryDelay is the wait before retry number n (1 based): base doubled per
// retry, then spread by up to 100 percent so apps failing together do not retry together.
// unit is a random value in [0,1).
func RetryDelay(n int, base time.Duration, unit float64) time.Duration {
	// ref: 101a5a65ce0e
	if n < 1 {
		n = 1
	}
	if n > 10 {
		n = 10
	}
	d := base << (n - 1)
	return d + time.Duration(float64(d)*unit)
}
