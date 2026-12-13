package api

import (
	"encoding/json"
	"net/http"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagemove"
)

type imagePrepullRequest struct {
	Node string `json:"node"`
	Ref  string `json:"ref"`
}

type imagePrepullResponse struct {
	Node   string `json:"node"`
	Ref    string `json:"ref"`
	Pulled bool   `json:"pulled"`
}

// handleImagePrepull handles POST /api/v1/images/prepull: warms one node with an image so
// the next deploy or an offline period does not wait on the registry. Public refs only.
func (rt *Router) handleImagePrepull(w http.ResponseWriter, r *http.Request) {
	// ref: b7a69bc565a9
	var req imagePrepullRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := imagemove.ValidateImageRef(req.Ref); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	inv, ok := rt.imageInventoryFor(w, req.Node)
	if !ok {
		return
	}
	puller, ok := inv.(docker.ImagePuller)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this node cannot pre-pull images")
		return
	}
	if err := puller.PullImage(r.Context(), req.Ref, nil); err != nil {
		writeError(w, http.StatusBadGateway, "pull failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, imagePrepullResponse{Node: req.Node, Ref: req.Ref, Pulled: true})
}
