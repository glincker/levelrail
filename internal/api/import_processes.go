package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/dokkussh"
	"github.com/glincker/levelrail/internal/platformimport"
)

type processImportRequest struct {
	SSH           *sshConnection `json:"ssh"`
	AllowPrivate  bool           `json:"allow_private"`
	AllowLoopback bool           `json:"allow_loopback"`
}

// handleDiscoverProcesses lists PM2 and systemd apps on an old host. Read only, credentials are wiped after.
func (rt *Router) handleDiscoverProcesses(w http.ResponseWriter, r *http.Request) {
	// ref: 94eb5885866b
	const need = "ssh connection details are required"
	req, ok := decodeJSON[processImportRequest](w, r, 1<<17, decodeMessage(need))
	if !ok {
		return
	}
	if req.SSH == nil {
		writeError(w, http.StatusBadRequest, need)
		return
	}
	defer req.SSH.wipe()
	policy, err := platformImportPolicy(platformImportRequest{AllowPrivate: req.AllowPrivate, AllowLoopback: req.AllowLoopback})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := req.SSH.config(policy)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if cfg.Fingerprint == "" && !cfg.InsecureHostKey {
		writeError(w, http.StatusBadRequest, "host_key_fingerprint is required: read the server's fingerprint first and confirm it (or set insecure_host_key)")
		return
	}
	if cfg.InsecureHostKey {
		rt.logger.Warn("api: process import: host key verification disabled", slog.String("host", cfg.Host))
	}
	runner := &dokkussh.Runner{Cfg: cfg, CommandTimeout: envDuration(envSSHTimeout, defaultSSHTimeout),
		MaxOutput: int64(envInt(envDokkuMaxOutput, defaultDokkuMaxOutput))}
	defer func() { _ = runner.Close() }()
	plan, err := platformimport.DiscoverProcesses(r.Context(), runner)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}
