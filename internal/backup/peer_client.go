package backup

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// PeerHTTPClient reaches another instance under the same address policy as WebDAV targets, without redirects.
func PeerHTTPClient() (*http.Client, error) {
	// ref: c1cf4be0a44e
	c := netguard.NewClient()
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		return nil, errors.New("backup: peer transport unavailable")
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: davDialControl}
	tr.DialContext = netguard.LiveDial(dialer)
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c, nil
}
