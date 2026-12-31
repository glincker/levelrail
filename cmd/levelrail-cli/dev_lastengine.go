package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const devLastEngineFile = "last-engine.json"

// devLastEngine is where the last start kept the server's data.
type devLastEngine struct {
	Engine string `json:"engine"`
	Volume string `json:"volume"`
}

// rememberEngine is best effort: a missing record only means nothing is compared next time.
func rememberEngine(dataDir, engine, volume string) {
	// ref: 64cef6d7a52e
	if data, err := json.Marshal(devLastEngine{Engine: engine, Volume: volume}); err == nil {
		_ = os.WriteFile(filepath.Join(dataDir, devLastEngineFile), data, 0o600)
	}
}

// checkLastEngine stops a start on another engine that would create a new, empty server.
func (c *devContainer) checkLastEngine(ctx context.Context, dataDir string) error {
	data, err := os.ReadFile(filepath.Join(dataDir, devLastEngineFile)) //nolint:gosec // our data dir
	var last devLastEngine
	if err != nil || json.Unmarshal(data, &last) != nil || last.Engine == "" || last.Engine == c.host || c.freshEngine {
		return nil
	}
	volumes, err := c.docker(ctx, "volume", "ls", "--quiet")
	if err != nil {
		return err
	}
	if slices.Contains(strings.Fields(volumes), last.Volume) {
		return nil
	}
	return fmt.Errorf("your data is in the engine at %s, and this start would use %s, which has none of it.\n"+
		"Use the old engine: DOCKER_HOST=%s %s dev\nStart empty here:   %s dev --fresh-engine",
		last.Engine, c.host, shellQuote(last.Engine), cliProg, cliProg)
}
