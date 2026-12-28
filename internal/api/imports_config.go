package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/configtranslate"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/platformimport"
)

// importConfigFileNames are the only files the config plan reads, so an
// uploaded bundle cannot smuggle other names into the translator.
// Names are matched exactly, so the nested devcontainer path is not a way to send other paths.
var importConfigFileNames = func() map[string]bool {
	out := map[string]bool{"Procfile": true, "app.json": true, "CHECKS": true}
	for _, name := range configtranslate.DevcontainerFiles {
		out[name] = true
	}
	return out
}()

type importConfigPlanRequest struct {
	Files     map[string]string `json:"files"`
	Stack     string            `json:"stack,omitempty"`
	Project   string            `json:"project,omitempty"`
	ImageRepo string            `json:"image_repo,omitempty"`
}

type importConfigPlanFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type importConfigPlanResponse struct {
	Detected []configtranslate.Format  `json:"detected"`
	Services []string                  `json:"services"`
	Findings []configtranslate.Finding `json:"findings"`
	Stack    string                    `json:"stack"`
	Files    []importConfigPlanFile    `json:"files"`
}

// handleImportConfigPlan translates an uploaded Procfile and app.json into
// reviewable stack documents. It reads nothing from disk or the network and
// creates nothing; the dashboard then dry-runs and applies them through the
// existing apply routes.
func (rt *Router) handleImportConfigPlan(w http.ResponseWriter, r *http.Request) {
	// ref: 59155c63997e
	req, ok := decodeJSON[importConfigPlanRequest](w, r, importPlanBodyLimit)
	if !ok {
		return
	}
	files := map[string][]byte{}
	for name, content := range req.Files {
		if !importConfigFileNames[name] {
			writeError(w, http.StatusBadRequest, "files may only be Procfile, app.json, CHECKS or devcontainer.json")
			return
		}
		files[name] = []byte(content)
	}
	res := configtranslate.Translate(files)
	if len(res.Detected) == 0 {
		writeError(w, http.StatusBadRequest, "no Procfile, app.json or devcontainer.json found in the upload")
		return
	}
	stack := strings.TrimSpace(req.Stack)
	if stack == "" {
		stack = "imported"
	}
	if err := iac.ValidateStackName(stack); err != nil {
		writeError(w, http.StatusBadRequest, "stack: "+err.Error())
		return
	}
	project := strings.TrimSpace(req.Project)
	if project == "" {
		project = stack
	}
	in, err := res.EmitInput(configtranslate.EmitOptions{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	emitted, err := platformimport.EmitStack(in, platformimport.EmitOptions{Stack: stack, Project: project, ImageRepo: strings.TrimSpace(req.ImageRepo)})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	out := importConfigPlanResponse{Detected: res.Detected, Findings: res.Findings, Stack: stack,
		Services: []string{}, Files: make([]importConfigPlanFile, 0, len(emitted))}
	if out.Findings == nil {
		out.Findings = []configtranslate.Finding{}
	}
	for name := range res.Fragment.Services {
		out.Services = append(out.Services, name)
	}
	sort.Strings(out.Services)
	for _, f := range emitted {
		out.Files = append(out.Files, importConfigPlanFile{Name: f.Name, Content: string(f.Content)})
	}
	writeJSON(w, http.StatusOK, out)
}
