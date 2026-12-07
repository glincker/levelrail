package eventhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Verify checks a "t=<unix>,v1=<hex>" signature header over "t.body" in constant
// time and rejects timestamps further than tolerance from now. Receivers copy it.
func Verify(secret, header string, body []byte, now time.Time, tolerance time.Duration) bool {
	// ref: 51c0efc1c757
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	if !hmac.Equal(got, m.Sum(nil)) {
		return false
	}
	age := now.Sub(time.Unix(unix, 0))
	return age <= tolerance && age >= -tolerance
}
