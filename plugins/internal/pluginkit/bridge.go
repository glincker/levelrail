package pluginkit

import (
	"context"
	"io"
	"net"
	"os"
	"sync"
)

// BridgeArg is the argument the host passes through `docker exec` to reach the plugin socket.
const BridgeArg = "rpc-bridge"

// BridgeIfRequested turns the process into a stdio to unix socket relay when started with
// BridgeArg, then exits. It opens no listener, so it adds no reachable surface.
func BridgeIfRequested() {
	if len(os.Args) != 2 || os.Args[1] != BridgeArg {
		return
	}
	os.Exit(runBridge(os.Getenv("PLUGIN_SOCKET"), os.Stdin, os.Stdout))
}

func runBridge(path string, in io.Reader, out io.Writer) int {
	if path == "" {
		return 2
	}
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "unix", path)
	if err != nil {
		return 1
	}
	defer func() { _ = conn.Close() }()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(out, conn)
	}()
	_, _ = io.Copy(conn, in)
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	wg.Wait()
	return 0
}
