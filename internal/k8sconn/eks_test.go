package k8sconn

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// AWS documented SigV4 query-string example (S3 GET with expires 86400).
func TestPresignV4MatchesAWSDocumentedVector(t *testing.T) {
	got := presignV4(presignInput{ //nolint:gosec // AWS documented example key
		Method: "GET", Host: "examplebucket.s3.amazonaws.com", Path: "/test.txt",
		PayloadHash: "UNSIGNED-PAYLOAD", Service: "s3", Region: "us-east-1",
		KeyID: "AKIAIOSFODNN7EXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		Now: time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC), Expires: 86400 * time.Second,
	})
	const want = "aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if !strings.HasSuffix(got, "&X-Amz-Signature="+want) {
		t.Fatalf("signature mismatch: %s", got)
	}
}

// AWS documented signing key and signature example (IAM ListUsers, 20150830).
func TestSigV4SignatureMatchesAWSDocumentedVector(t *testing.T) {
	toSign := "AWS4-HMAC-SHA256\n20150830T123600Z\n20150830/us-east-1/iam/aws4_request\nf536975d06c0309214f805bb90ccff089219ecd68b2577efef23edd43b7e1a59"
	got := sigV4Signature("wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "20150830", "us-east-1", "iam", toSign)
	const want = "5d672d79c15b13162d9279b0855cfba6789a8edb4c82c400e06b5924a6f2b5d7"
	if got != want {
		t.Fatalf("signature = %s", got)
	}
}

func eksCreds() EKSCredentials {
	//nolint:gosec // AWS documented example key
	return EKSCredentials{Region: "eu-west-1", ClusterName: "prod", KeyID: "AKIAIOSFODNN7EXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
}

func TestEKSTokenShape(t *testing.T) {
	c := eksCreds()
	c.SessionToken = "tok+/="
	tok, err := EKSToken(c, time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	if err != nil || !strings.HasPrefix(tok, "k8s-aws-v1.") {
		t.Fatalf("token = %q err = %v", tok, err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(tok, "k8s-aws-v1."))
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(string(raw))
	if err != nil || u.Host != "sts.eu-west-1.amazonaws.com" {
		t.Fatalf("url = %s", raw)
	}
	q := u.Query()
	if q.Get("Action") != "GetCallerIdentity" || q.Get("X-Amz-Expires") != "60" ||
		q.Get("X-Amz-SignedHeaders") != "host;x-k8s-aws-id" || q.Get("X-Amz-Security-Token") != "tok+/=" || q.Get("X-Amz-Signature") == "" {
		t.Fatalf("query = %v", q)
	}
	if strings.Contains(tok, c.Secret) || strings.Contains(string(raw), c.Secret) {
		t.Fatal("secret leaked into the token")
	}
}

func TestEKSTokenBindsClusterName(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	a, _ := EKSToken(eksCreds(), now)
	other := eksCreds()
	other.ClusterName = "staging"
	b, _ := EKSToken(other, now)
	if a == b {
		t.Fatal("cluster name must change the signature")
	}
}

func TestEKSTokenCacheUntilThirtySecondsBeforeExpiry(t *testing.T) {
	c := eksCreds()
	c.ClusterName = "cache-test"
	t0 := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	a, _ := EKSTokenCached(c, t0)
	if b, _ := EKSTokenCached(c, t0.Add(29*time.Second)); a != b {
		t.Fatal("token should be reused inside the window")
	}
	if b, _ := EKSTokenCached(c, t0.Add(31*time.Second)); a == b {
		t.Fatal("token should be minted again after the margin")
	}
}

func TestEKSValidateRefusesBadInputWithoutEchoingValues(t *testing.T) {
	for _, mut := range []func(*EKSCredentials){
		func(c *EKSCredentials) { c.Region = "not a region" },
		func(c *EKSCredentials) { c.ClusterName = "bad name\n" },
		func(c *EKSCredentials) { c.KeyID = "short" },
		func(c *EKSCredentials) { c.Secret = "" },
		func(c *EKSCredentials) { c.Secret = "has space" },
	} {
		c := eksCreds()
		mut(&c)
		err := c.Validate()
		if err == nil || strings.Contains(err.Error(), "has space") {
			t.Fatalf("validate = %v", err)
		}
	}
}

func TestEKSClientSendsTokenOnTextRequests(t *testing.T) {
	var got string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("line"))
	}))
	defer srv.Close()
	creds := serverCreds(srv)
	e := eksCreds()
	creds.EKS = &e
	c, err := NewClient(context.Background(), Config{Creds: creds, Guard: trafficpolicy.EgressGuard{AllowLoopback: true}, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.getText(context.Background(), "/x", 100); err != nil || !strings.HasPrefix(got, "Bearer k8s-aws-v1.") {
		t.Fatalf("auth = %q err = %v", got, err)
	}
}

func TestEKSPartitionHostsAndServerHost(t *testing.T) {
	if stsHost("cn-north-1") != "sts.cn-north-1.amazonaws.com.cn" || stsHost("us-gov-west-1") != "sts.us-gov-west-1.amazonaws.com" {
		t.Fatal("partition host wrong")
	}
	for host, want := range map[string]bool{
		"https://AB.gr7.eu-west-1.eks.amazonaws.com": true, "https://AB.eks.amazonaws.com.cn": true,
		"https://evil.example.com": false, "https://eks.amazonaws.com.evil.io": false, "https://x.eks.amazonaws.com@evil.io": false,
	} {
		if EKSHostAllowed(host) != want {
			t.Errorf("%s allowed = %v", host, !want)
		}
	}
}

func TestEKSForgetDropsCachedToken(t *testing.T) {
	c := eksCreds()
	c.ClusterName = "forget-test"
	t0 := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	a, _ := EKSTokenCached(c, t0)
	EKSForget(c)
	if b, _ := EKSTokenCached(c, t0.Add(time.Second)); a == b {
		t.Fatal("token should be minted again after forget")
	}
}
