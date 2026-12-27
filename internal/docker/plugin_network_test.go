package docker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	dockernetwork "github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
)

// errAny stands for any error in a test table.
var errAny = errors.New("any")

func TestEnsureIsolatedNetworkKeepsMembersFromHost(t *testing.T) {
	for _, tc := range []struct {
		version string
		opts    IsolatedNetworkOptions
		want    string
		wantErr error
	}{
		{"28.5.2", IsolatedNetworkOptions{Internal: true, NoHostAccess: true}, "isolated", nil},
		{"27.5.1", IsolatedNetworkOptions{Internal: true, NoHostAccess: true}, "", ErrHostIsolationUnsupported},
		{"unknown", IsolatedNetworkOptions{Internal: true, NoHostAccess: true}, "", ErrHostIsolationUnsupported},
		{"", IsolatedNetworkOptions{Internal: true, NoHostAccess: true}, "", errAny},
		{"27.5.1", IsolatedNetworkOptions{Internal: true}, "", nil},
		{"28.5.2", IsolatedNetworkOptions{Internal: true}, "", nil},
		{"28.5.2", IsolatedNetworkOptions{NoHostAccess: true}, "", errAny},
	} {
		var created dockerclient.NetworkCreateOptions
		creates := 0
		c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/version"):
				if tc.version == "" {
					jsonError(w, http.StatusInternalServerError, "no version")
					return
				}
				jsonOK(w, map[string]string{"Version": tc.version})
			case strings.HasSuffix(r.URL.Path, "/networks/create"):
				creates++
				_ = json.NewDecoder(r.Body).Decode(&created)
				jsonOK(w, dockernetwork.CreateResponse{ID: "n1"})
			case strings.Contains(r.URL.Path, "/networks/"):
				jsonError(w, http.StatusNotFound, "no such network")
			default:
				jsonOK(w, map[string]string{})
			}
		})
		if tc.wantErr != nil {
			_, _, err := c.EnsureIsolatedNetwork(context.Background(), "n", tc.opts)
			if err == nil || creates != 0 || (!errors.Is(tc.wantErr, errAny) && !errors.Is(err, tc.wantErr)) {
				t.Errorf("%q %+v: err %v after %d creates, want a refusal", tc.version, tc.opts, err, creates)
			}
			continue
		}
		if _, ok, err := c.EnsureIsolatedNetwork(context.Background(), "n", tc.opts); err != nil || !ok {
			t.Fatalf("%s %+v: created %v, %v", tc.version, tc.opts, ok, err)
		}
		if created.Options[gatewayModeIPv4] != tc.want || created.Options[gatewayModeIPv6] != tc.want || created.Internal != tc.opts.Internal {
			t.Errorf("%s %+v: options %v internal %v", tc.version, tc.opts, created.Options, created.Internal)
		}
	}
}
