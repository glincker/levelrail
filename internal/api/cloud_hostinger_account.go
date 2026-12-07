package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const providerHostinger = "hostinger"

var errHostingerNoProvision = errors.New("hostinger accounts list and manage existing machines, they do not provision new ones")

// hostingerBaseURL resolves the API address from the runtime setting; the test seam skips the https rule.
func (rt *Router) hostingerBaseURL(ctx context.Context) string {
	// ref: 78bf21fe72d8
	if rt.hostingerTestBase != "" {
		return rt.hostingerTestBase
	}
	if rt.runtimeSettings != nil {
		if v := rt.runtimeSettings.String(ctx, runtimesettings.KeyProvidersHostingerAPIBaseURL); v != "" && runtimesettings.HostingerBaseURLPermitted(v) {
			return v
		}
	}
	return runtimesettings.DefaultHostingerAPIBaseURL
}

// newHostingerClient is the single place a Hostinger token meets the network.
func (rt *Router) newHostingerClient(ctx context.Context, token string) *provision.Hostinger {
	return provision.NewHostinger(rt.hostingerBaseURL(ctx), token)
}

// hostingerCheckResult runs the read-only data-centers call and maps the failure to a class without echoing provider text.
func (rt *Router) hostingerCheckResult(ctx context.Context, token string) cloudCheckResult {
	err := rt.newHostingerClient(ctx, token).Verify(ctx)
	if err == nil {
		return cloudCheckResult{OK: true, Class: cloudconn.ClassOK, Message: cloudCheckMessages[cloudconn.ClassOK]}
	}
	class := cloudconn.ClassUnreachable
	var pe *provision.ProviderError
	if errors.As(err, &pe) {
		class = cloudconn.ClassUnknown
		if pe.Status == http.StatusUnauthorized || pe.Status == http.StatusForbidden {
			class = cloudconn.ClassAuthFailed
		}
	}
	return cloudCheckResult{Class: class, Message: cloudCheckMessages[class]}
}

// hostingerNodeProvisioner lets the shared connect and verify flow treat Hostinger like the other token providers.
type hostingerNodeProvisioner struct{ h *provision.Hostinger }

func (p hostingerNodeProvisioner) ListRegions(ctx context.Context) ([]provision.Region, error) {
	return nil, p.h.Verify(ctx)
}

func (hostingerNodeProvisioner) ListSizes(context.Context, string) ([]provision.Size, error) {
	return nil, errHostingerNoProvision
}

func (hostingerNodeProvisioner) CreateServer(context.Context, provision.CreateOpts) (string, string, error) {
	return "", "", errHostingerNoProvision
}

func (hostingerNodeProvisioner) GetServer(context.Context, string) (provision.ServerStatus, string, error) {
	return "", "", errHostingerNoProvision
}

func (hostingerNodeProvisioner) DeleteServer(context.Context, string) error {
	return errHostingerNoProvision
}
