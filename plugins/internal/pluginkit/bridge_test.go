package pluginkit

import (
	"bytes"
	"context"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestBridgeRelaysBothWaysAndFailsWithoutSocket(t *testing.T) {
	if runBridge("", strings.NewReader(""), io.Discard) == 0 {
		t.Fatal("empty socket path must fail")
	}
	if runBridge(filepath.Join(t.TempDir(), "none.sock"), strings.NewReader(""), io.Discard) == 0 {
		t.Fatal("missing socket must fail")
	}
	sock := filepath.Join(t.TempDir(), "p.sock")
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", sock)
	if err != nil {
		t.Skip("unix sockets unavailable")
	}
	go func() {
		c, err := lis.Accept()
		if err != nil {
			return
		}
		b, _ := io.ReadAll(c)
		_, _ = c.Write(bytes.ToUpper(b))
		_ = c.Close()
	}()
	var out bytes.Buffer
	if code := runBridge(sock, strings.NewReader("ping"), &out); code != 0 || out.String() != "PING" {
		t.Fatalf("code=%d out=%q", code, out.String())
	}
}
