package webhookinbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func testMAC(key []byte, message string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return mac.Sum(nil)
}

func TestVerifyProviderSignatures(t *testing.T) {
	const body = `{"id":"evt_1"}`
	const tolerance = 5 * time.Minute
	now := time.Unix(1_800_000_000, 0)
	raw := []byte("0123456789abcdef0123456789abcdef")
	encoded := "whsec_" + base64.StdEncoding.EncodeToString(raw)

	standard := func(ts string) map[string]string {
		sig := base64.StdEncoding.EncodeToString(testMAC(raw, "msg_1."+ts+"."+body))
		return map[string]string{
			HeaderStandardID: "msg_1", HeaderStandardTimestamp: ts,
			HeaderStandardSignature: "v1,b2xk v1," + sig,
		}
	}
	providers := []struct {
		mode, secret, signature string
		headers                 func(ts string) map[string]string
	}{
		{ModeStripe, "whsec_stripe_test_secret", HeaderStripeSignature, func(ts string) map[string]string {
			sig := hex.EncodeToString(testMAC([]byte("whsec_stripe_test_secret"), ts+"."+body))
			return map[string]string{HeaderStripeSignature: "t=" + ts + ",v1=0000,v1=" + sig + ",v0=ffff"}
		}},
		{ModeSlack, "slack-signing-secret", HeaderSlackSignature, func(ts string) map[string]string {
			sig := hex.EncodeToString(testMAC([]byte("slack-signing-secret"), "v0:"+ts+":"+body))
			return map[string]string{HeaderSlackTimestamp: ts, HeaderSlackSignature: "v0=" + sig}
		}},
		{ModeGitLab, encoded, HeaderStandardSignature, standard},
		{ModeStandard, encoded, HeaderStandardSignature, standard},
	}
	cases := []struct {
		name    string
		age     time.Duration
		body    string
		missing bool
		want    bool
	}{
		{name: "good", body: body, want: true},
		{name: "tampered", body: `{"id":"evt_2"}`},
		{name: "stale", age: tolerance + time.Second, body: body},
		{name: "from the future", age: -tolerance - time.Second, body: body},
		{name: "missing signature", body: body, missing: true},
	}
	for _, p := range providers {
		for _, c := range cases {
			t.Run(p.mode+"/"+c.name, func(t *testing.T) {
				h := http.Header{}
				for name, value := range p.headers(strconv.FormatInt(now.Add(-c.age).Unix(), 10)) {
					h.Set(name, value)
				}
				if c.missing {
					h.Del(p.signature)
				}
				key, ok := Verify(p.mode, []byte(p.secret), h, []byte(c.body), now, tolerance)
				if ok != c.want || (key != "") != c.want {
					t.Fatalf("Verify = %q, %v; want ok %v", key, ok, c.want)
				}
			})
		}
		t.Run(p.mode+"/retry keeps the dedupe key", func(t *testing.T) {
			var keys []string
			for _, at := range []time.Time{now, now.Add(time.Minute)} {
				h := http.Header{}
				for name, value := range p.headers(strconv.FormatInt(at.Unix(), 10)) {
					h.Set(name, value)
				}
				key, ok := Verify(p.mode, []byte(p.secret), h, []byte(body), at, tolerance)
				if !ok {
					t.Fatal("signature refused")
				}
				keys = append(keys, key)
			}
			if keys[0] != keys[1] {
				t.Fatalf("keys differ: %q, %q", keys[0], keys[1])
			}
		})
	}
}
