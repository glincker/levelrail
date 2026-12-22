package docker

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestRedactMountSecrets(t *testing.T) {
	got := RedactMountSecrets("failed: addr=nas,username=u,password=se,,cret,vers=3.0")
	if strings.Contains(got, "cret") || !strings.Contains(got, "vers=3.0") {
		t.Fatalf("RedactMountSecrets() = %q", got)
	}
}

func TestEnsureShareVolumeUnreachableNAS(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	// A closed port fails before any Engine API call, so no client is needed.
	err = (&Client{}).EnsureShareVolume(context.Background(), ShareVolume{Name: "v", Address: address})
	if err == nil || !strings.Contains(err.Error(), "not reachable") {
		t.Fatalf("err = %v", err)
	}
}

func TestRedactMountSecretsPasswordWithSpaces(t *testing.T) {
	got := RedactMountSecrets("mount: data: username=u,password=p@ss,, hunter two,addr=nas,vers=3.0: permission denied")
	if strings.Contains(got, "hunter") || !strings.Contains(got, "password=***,addr=nas") || !strings.Contains(got, "permission denied") {
		t.Fatalf("RedactMountSecrets() = %q", got)
	}
}
