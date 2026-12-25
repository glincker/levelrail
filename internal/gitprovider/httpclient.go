package gitprovider

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

// AllowPrivateEnv lets git provider clients reach internal addresses, for
// example GitHub Enterprise or Bitbucket Server on a private network.
const AllowPrivateEnv = "APP_GIT_ALLOW_PRIVATE_NETWORKS"

// maxRedirects matches net/http's own default.
const maxRedirects = 10

// ErrRedirectRefused means a server tried to send a credentialed request elsewhere.
var ErrRedirectRefused = errors.New("gitprovider: refused a redirect to another host or from https to http")

// NewGuardedClient returns an SSRF-guarded HTTP client with the shared git provider timeout.
// It refuses a redirect that would carry a credential to another host or down to http.
// It also trusts the operator's own root CAs, for a self-hosted server behind a private CA.
func NewGuardedClient() *http.Client {
	client := netguard.DefaultTrust.Wrap(netguard.NewClientAllowing(AllowPrivateEnv))
	client.Timeout = 20 * time.Second
	client.CheckRedirect = checkRedirect
	return client
}

// checkRedirect keeps a credential on its origin. It reads the first request,
// because net/http may already have dropped the header from the next one.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("gitprovider: too many redirects")
	}
	if via[0].Header.Get("Authorization") == "" {
		return nil
	}
	prev := via[len(via)-1].URL
	if !strings.EqualFold(req.URL.Host, prev.Host) || (prev.Scheme == "https" && req.URL.Scheme != "https") {
		return ErrRedirectRefused
	}
	return nil
}
