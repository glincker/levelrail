package wellknown

import "time"

// The states of a security.txt that needs attention.
const (
	StatusExpiring = "expiring"
	StatusExpired  = "expired"
)

// ExpiryStatus reports whether a security.txt has expired or expires within lead.
// Empty means nothing to say, including content without a readable Expires.
func ExpiryStatus(content string, now time.Time, lead time.Duration) (string, time.Time) {
	// ref: 4ca718b4c1a6
	at, ok := SecurityExpiry(content)
	switch {
	case !ok:
		return "", time.Time{}
	case !at.After(now):
		return StatusExpired, at
	case at.Sub(now) <= lead:
		return StatusExpiring, at
	}
	return "", at
}
