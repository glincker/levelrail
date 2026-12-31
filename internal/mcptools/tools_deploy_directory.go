package mcptools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
)

type deployDirectoryInput struct {
	Dir        string `json:"dir" jsonschema:"folder on this machine to upload"`
	Name       string `json:"name,omitempty" jsonschema:"app name, default the folder name"`
	Port       int    `json:"port,omitempty" jsonschema:"container port, required for a new app"`
	Dockerfile string `json:"dockerfile,omitempty" jsonschema:"Dockerfile path inside the folder"`
	Digest     string `json:"digest,omitempty" jsonschema:"digest from the plan; set it to deploy"`
}

type deployDirectoryOutput struct {
	App       string   `json:"app"`
	Planned   bool     `json:"planned,omitempty"`
	NewApp    bool     `json:"new_app,omitempty"`
	BuildType string   `json:"build_type"`
	Files     int      `json:"files"`
	Bytes     int64    `json:"bytes"`
	Skipped   []string `json:"skipped_secret_files,omitempty"`
	Digest    string   `json:"digest,omitempty"`
	DeployID  string   `json:"deploy_id,omitempty"`
	Status    string   `json:"status,omitempty"`
	Note      string   `json:"note,omitempty"`
}

func registerDeployDirectoryTool(server *mcp.Server, client *apiclient.Client, localFiles bool) {
	// ref: 08e20c763a5c
	addTool(server, &mcp.Tool{
		Name:        "deploy_directory",
		Description: "Upload a local folder and deploy it. Without digest it only returns the plan.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deployDirectoryInput) (*mcp.CallToolResult, deployDirectoryOutput, error) {
		// A network server would read its own disk, not the caller's.
		if !localFiles {
			return nil, deployDirectoryOutput{}, errors.New("deploy_directory: only the local stdio server can read a folder; run levelrail-mcp over stdio")
		}
		out, err := deployDirectory(ctx, client, in)
		return nil, out, err
	})
}

// packDirectory writes the upload archive to a temp file and returns it with the plan and content digest.
func packDirectory(ctx context.Context, dir string, maxBytes int64) (*os.File, sourceupload.Plan, string, int64, error) {
	var plan sourceupload.Plan
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, plan, "", 0, fmt.Errorf("deploy_directory: resolve %q: %w", dir, err)
	}
	home, _ := os.UserHomeDir()
	if abs == filepath.Dir(abs) || abs == home {
		return nil, plan, "", 0, fmt.Errorf("deploy_directory: refusing to upload %s, point at the project folder", abs)
	}
	if st, serr := os.Stat(abs); serr != nil || !st.IsDir() {
		return nil, plan, "", 0, fmt.Errorf("deploy_directory: %q is not a readable folder", dir)
	}
	plan, err = sourceupload.Scan(ctx, abs, sourceupload.Options{MaxBytes: maxBytes})
	if err != nil {
		return nil, plan, "", 0, fmt.Errorf("deploy_directory: scan (limit %s): %w", envPagesUploadMax, err)
	}
	if len(plan.Files) == 0 {
		return nil, plan, "", 0, errors.New("deploy_directory: nothing to upload, every file is ignored")
	}
	var secret []string
	for _, f := range plan.Files {
		if sourceupload.LooksSecret(f.Path) {
			secret = append(secret, f.Path)
		}
	}
	if len(secret) > 0 {
		return nil, plan, "", 0, fmt.Errorf("deploy_directory: these look like secret files, add them to .gitignore and set values as app secrets: %s", strings.Join(secret, ", "))
	}
	tmp, err := os.CreateTemp("", "dir-upload-*.tar.gz")
	if err != nil {
		return nil, plan, "", 0, fmt.Errorf("deploy_directory: temp archive: %w", err)
	}
	fail := func(err error) (*os.File, sourceupload.Plan, string, int64, error) {
		closeTemp(tmp)
		return nil, plan, "", 0, err
	}
	if err := plan.WriteArchive(ctx, tmp); err != nil {
		return fail(fmt.Errorf("deploy_directory: pack: %w", err))
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return fail(fmt.Errorf("deploy_directory: measure archive: %w", err))
	}
	if size > maxBytes {
		return fail(fmt.Errorf("deploy_directory: archive is %d bytes, over the %d byte limit (%s)", size, maxBytes, envPagesUploadMax))
	}
	h := sha256.New()
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fail(fmt.Errorf("deploy_directory: rewind archive: %w", err))
	}
	if _, err := io.Copy(h, tmp); err != nil {
		return fail(fmt.Errorf("deploy_directory: hash archive: %w", err))
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fail(fmt.Errorf("deploy_directory: rewind archive: %w", err))
	}
	return tmp, plan, hex.EncodeToString(h.Sum(nil)), size, nil
}

func closeTemp(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
}

func deployDirectory(ctx context.Context, c *apiclient.Client, in deployDirectoryInput) (deployDirectoryOutput, error) {
	var out deployDirectoryOutput
	if strings.TrimSpace(in.Dir) == "" {
		return out, errors.New("deploy_directory: dir is required")
	}
	out.App = strings.TrimSpace(in.Name)
	if out.App == "" {
		abs, err := filepath.Abs(in.Dir)
		if err != nil {
			return out, fmt.Errorf("deploy_directory: resolve %q: %w", in.Dir, err)
		}
		out.App = strings.ToLower(strings.Trim(filepath.Base(abs), "."))
	}
	if !appNamePattern().MatchString(out.App) {
		return out, fmt.Errorf("deploy_directory: %q is not a valid app name, pass name", out.App)
	}
	tmp, plan, digest, size, err := packDirectory(ctx, in.Dir, pagesEnvInt(envPagesUploadMax, defaultPagesUploadMax))
	if err != nil {
		return out, err
	}
	defer closeTemp(tmp)
	out.Files, out.Bytes, out.Skipped = len(plan.Files), plan.Total, plan.SecretSkipped

	dockerfile := in.Dockerfile
	if dockerfile == "" && slices.ContainsFunc(plan.Files, func(f sourceupload.File) bool { return f.Path == "Dockerfile" }) {
		dockerfile = "Dockerfile"
	}
	out.BuildType = spec.BuildRailpack
	if dockerfile != "" {
		out.BuildType = spec.BuildDockerfile
	}

	if _, err := c.GetApp(ctx, out.App); err != nil {
		var apiErr *apiclient.APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
			return out, fmt.Errorf("deploy_directory: look up app %q: %w", out.App, err)
		}
		out.NewApp = true
		if in.Port <= 0 {
			return out, fmt.Errorf("deploy_directory: app %q is new, pass port", out.App)
		}
	}
	if in.Digest != digest {
		out.Planned, out.Digest = true, digest
		out.Note = "nothing changed; call again with this digest to deploy"
		if in.Digest != "" {
			out.Note = "the folder changed since the plan; check it and call again with this digest"
		}
		return out, nil
	}

	if out.NewApp {
		if _, err := c.CreateApp(ctx, apiclient.AppResource{Name: out.App, Image: out.App + spec.PendingImageTag, Port: in.Port}); err != nil {
			return out, fmt.Errorf("deploy_directory: create app %q: %w", out.App, err)
		}
	}
	up, err := c.UploadSource(ctx, out.App, tmp, size, nil)
	if err != nil {
		return out, fmt.Errorf("deploy_directory: upload: %w", err)
	}
	trig, err := c.TriggerBuild(ctx, out.App, apiclient.BuildTriggerRequest{
		UploadHash: up.Hash, ImageRepo: out.App, Build: apiclient.BuildTriggerRequestBuild{Type: out.BuildType, Path: dockerfile},
	})
	if err != nil {
		return out, fmt.Errorf("deploy_directory: start build: %w", err)
	}
	out.DeployID = trig.ID
	window := time.Duration(pagesEnvInt(envPagesWaitSecs, defaultPagesWaitSecs)) * time.Second
	res, err := c.WaitForDeploy(ctx, out.App, trig.ID, apiclient.WaitOptions{Interval: 2 * time.Second, Window: window, Progress: deployProgress(ctx)})
	if err != nil {
		return out, fmt.Errorf("deploy_directory: deploy %s keeps running, check it with wait_for_deploy: %w", trig.ID, err)
	}
	out.Status = res.Deploy.Outcome
	if !res.Done {
		out.Status, out.Note = "timeout", "still deploying; follow it with wait_for_deploy"
		return out, nil
	}
	out.Note = res.Deploy.Error
	return out, nil
}
