package localbuild

import (
	"context"
	"os/exec"
)

// BuildxHelp says what to do when docker has no buildx plugin.
const BuildxHelp = "docker has no buildx plugin. With Homebrew: brew install docker-buildx, then add its plugin folder to \"cliPluginsExtraDirs\" in the Docker config (brew info docker-buildx shows it)"

// HasBuildx asks the docker command at bin whether it can run buildx.
func HasBuildx(ctx context.Context, bin string) bool {
	// ref: b995151ceb10
	return exec.CommandContext(ctx, bin, "buildx", "version").Run() == nil //nolint:gosec // docker from PATH, fixed argv
}
