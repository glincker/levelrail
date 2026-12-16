package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/store"
)

// WithImageSignatureGate gives the API the same policy and build record lookups the deploy pipeline uses.
func WithImageSignatureGate(g imagesig.Gate) Option {
	return func(rt *Router) { rt.imageSigGate = &g }
}

// signatureGate is the shared gate with the boot policy of this router applied.
func (rt *Router) signatureGate() imagesig.Gate {
	var g imagesig.Gate
	if rt.imageSigGate != nil {
		g = *rt.imageSigGate
	}
	// Only an explicit enforce overrides the shared gate, so API and pipeline agree.
	if rt.imageVerifyMode == ImageVerifyEnforce {
		g.EnvMode = rt.imageVerifyMode
	}
	if g.EnvMode == "" && rt.imageVerifyRequested == ImageVerifyEnforce {
		g.EnvMode = ImageVerifyEnforce
	}
	if rt.imageVerifyKey != nil && len(g.EnvKeys) == 0 {
		if der, err := x509.MarshalPKIXPublicKey(rt.imageVerifyKey); err == nil {
			g.EnvKeys = []string{string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}
		}
	}
	// Without a shared recorder the router writes the audit row itself, for every outcome.
	if g.Record == nil {
		g.Record = rt.auditImageSignatureEvent
	}
	return g
}

// enforceImageSignatureApp runs the shared gate for app. localID is the image ID of a
// local build, which passes only with a signed build record of that app. The returned
// status is non-zero when the image must not start.
func (rt *Router) enforceImageSignatureApp(ctx context.Context, app, image, localID string) (int, string) {
	g := rt.signatureGate()
	digest := docker.ImageDigestOf(image)
	if digest == "" {
		digest = localID
	}
	err := g.CheckImage(ctx, app, "", image, digest, nil)
	if err == nil {
		return 0, ""
	}
	msg, ok := signatureRefusal(err)
	if !ok {
		msg = "signature enforcement is on and the policy could not be checked"
	}
	switch {
	case strings.Contains(msg, "policy could not be read"):
		msg = "signature enforcement is on and the project policy could not be read"
	case docker.ImageDigestOf(image) == "":
		msg = "signature enforcement is on and this image is not pinned to a registry digest or built by Levelrail for this app, so it cannot be verified"
	default:
		msg = "signature enforcement is on and the image failed verification: " + msg
	}
	return http.StatusConflict, msg
}

// routerImageSignatureHook lets deploy.ImageTrigger run the API policy on a resolved image.
type routerImageSignatureHook struct{ rt *Router }

func (h routerImageSignatureHook) CheckImage(ctx context.Context, app, attemptID, image, digest string, auth *docker.RegistryAuth) error {
	return h.rt.signatureGate().CheckImage(ctx, app, attemptID, image, digest, auth)
}

// signatureRefusal returns the operator text of a refused deploy, ok false for other errors.
func signatureRefusal(err error) (string, bool) {
	if !errors.Is(err, imagesig.ErrInvalid) {
		return "", false
	}
	_, msg, found := strings.Cut(err.Error(), imagesig.CodeInvalid+": ")
	if !found {
		return err.Error(), true
	}
	return msg, true
}

// auditActionImageSignatureChecked matches the row the deploy pipeline gate writes.
const auditActionImageSignatureChecked = "image.signature.checked"

// enforceServiceImageSignature applies the instance signature policy to apps that
// start from a registry image without the deploy pipeline (create, clone, canary).
// A local image passes only when a signed build record of this app names its image ID.
func (rt *Router) enforceServiceImageSignature(ctx context.Context, svc store.DesiredService) (int, string) {
	// ref: 285dfb104b1c
	if svc.Image == "" {
		return 0, ""
	}
	localID := ""
	if svc.ImageIDRef != "" && svc.ImageIDRef == svc.Image {
		localID = svc.ImageID
	}
	return rt.enforceImageSignatureApp(imagesig.WithProjectID(ctx, svc.ProjectID), svc.Name, svc.Image, localID)
}

// enforceImageSignatureFor checks an image for an existing app, whose project comes from its row.
func (rt *Router) enforceImageSignatureFor(ctx context.Context, app, image string) (int, string) {
	return rt.enforceImageSignatureApp(ctx, app, image, "")
}

// auditImageSignatureEvent records app, image ref, outcome and reason only, never credentials.
func (rt *Router) auditImageSignatureEvent(ctx context.Context, e imagesig.Event) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	body, _ := json.Marshal(map[string]string{"app": e.App, "image": e.Image, "digest": e.Digest, "mode": e.Mode,
		"outcome": e.Outcome, "reason": e.Reason, "key_fingerprint": e.KeyFingerprint})
	status := http.StatusOK
	if e.Outcome == imagesig.OutcomeBlocked {
		status = http.StatusConflict
	}
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "imagesig", ActorName: "image signature check", Ability: "deploy",
		Method: "POST", Path: "/api/v1/apps/" + e.App + "/deploys", StatusCode: status,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: auditActionImageSignatureChecked, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: image signature audit failed", slog.String("app", e.App), slog.String("error", err.Error()))
	}
}

// refuseUnsignedService writes the 409 refusal and reports whether the caller must stop.
func (rt *Router) refuseUnsignedService(ctx context.Context, w http.ResponseWriter, svc store.DesiredService) bool {
	status, msg := rt.enforceServiceImageSignature(ctx, svc)
	if status == 0 {
		return false
	}
	writeError(w, status, msg)
	return true
}

// previewSignatureScope makes a preview check against its parent app's project, since the
// preview row lives in a generated project that carries no signing policy.
func (rt *Router) previewSignatureScope(ctx context.Context, names ...string) (context.Context, error) {
	for _, n := range names {
		svc, err := rt.apps.GetDesiredService(ctx, n)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return ctx, err
		}
		return imagesig.WithProjectID(ctx, svc.ProjectID), nil
	}
	return ctx, nil
}
