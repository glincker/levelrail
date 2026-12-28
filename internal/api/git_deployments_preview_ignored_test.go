package api

import (
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/githubapp"
)

// A preview that was never built must not show as deployed on the pull request.
func TestDeploymentStateForIgnoredDeliveryIsNotSuccess(t *testing.T) {
	for _, msg := range []string{
		"ignored: fork pull request #7 needs operator approval\n",
		"ignored: preview limit reached\n",
		"ignored: approval is no longer current for this pull request\n",
	} {
		if got := deploymentStateFor(http.StatusOK, msg); got != githubapp.DeploymentInactive {
			t.Errorf("deploymentStateFor(200, %q) = %s, want %s", msg, got, githubapp.DeploymentInactive)
		}
	}
}
