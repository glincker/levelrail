package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// appHelperSpec is one init step or sidecar as edited. Env values are write
// only: reads list env_keys, and keep_env retains stored values by key.
type appHelperSpec struct {
	Name    string            `json:"name"`
	Image   string            `json:"image,omitempty"`
	Command []string          `json:"command,omitempty"`
	Timeout string            `json:"timeout,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	KeepEnv []string          `json:"keep_env,omitempty"`
	EnvKeys []string          `json:"env_keys,omitempty"`
}

type appHelpersConfig struct {
	Init     []appHelperSpec `json:"init"`
	Sidecars []appHelperSpec `json:"sidecars"`
}

func helperEnvKeys(env map[string]string) []string {
	// ref: 96342d6498de
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func helpersConfigOf(svc *store.DesiredService) appHelpersConfig {
	out := appHelpersConfig{Init: []appHelperSpec{}, Sidecars: []appHelperSpec{}}
	for _, ic := range svc.InitContainers {
		out.Init = append(out.Init, appHelperSpec{Name: ic.Name, Image: ic.Image, Command: ic.Command, Timeout: ic.Timeout, EnvKeys: helperEnvKeys(ic.Env)})
	}
	for _, sc := range svc.Sidecars {
		out.Sidecars = append(out.Sidecars, appHelperSpec{Name: sc.Name, Image: sc.Image, Command: sc.Command, EnvKeys: helperEnvKeys(sc.Env)})
	}
	return out
}

// mergedHelperEnv is the submitted values plus the stored ones named in keep.
func mergedHelperEnv(h appHelperSpec, stored map[string]string) (map[string]string, error) {
	env := map[string]string{}
	for _, k := range h.KeepEnv {
		v, ok := stored[k]
		if !ok {
			return nil, errors.New(h.Name + ": no stored env value for " + k)
		}
		env[k] = v
	}
	for k, v := range h.Env {
		if k == "" {
			return nil, errors.New(h.Name + ": env names must not be empty")
		}
		env[k] = v
	}
	if len(env) == 0 {
		return nil, nil
	}
	return env, nil
}

// applyHelpersConfig replaces svc's helpers with cfg, in the order given.
func applyHelpersConfig(svc *store.DesiredService, cfg appHelpersConfig) error {
	oldInit := map[string]map[string]string{}
	for _, ic := range svc.InitContainers {
		oldInit[ic.Name] = ic.Env
	}
	oldSide := map[string]map[string]string{}
	for _, sc := range svc.Sidecars {
		oldSide[sc.Name] = sc.Env
	}
	var init []spec.InitContainer
	for _, h := range cfg.Init {
		env, err := mergedHelperEnv(h, oldInit[h.Name])
		if err != nil {
			return err
		}
		init = append(init, spec.InitContainer{Name: h.Name, Image: h.Image, Command: h.Command, Timeout: h.Timeout, Env: env})
	}
	var sidecars []spec.Sidecar
	for _, h := range cfg.Sidecars {
		env, err := mergedHelperEnv(h, oldSide[h.Name])
		if err != nil {
			return err
		}
		sidecars = append(sidecars, spec.Sidecar{Name: h.Name, Image: h.Image, Command: h.Command, Env: env})
	}
	if err := spec.ValidateHelpers(svc.Name, init, sidecars); err != nil {
		return err
	}
	for _, image := range helperImages(init, sidecars) {
		if err := validateImageReference(image); err != nil {
			return errors.New("image " + image + ": " + err.Error())
		}
	}
	svc.InitContainers, svc.Sidecars = init, sidecars
	return nil
}

func helperImages(init []spec.InitContainer, sidecars []spec.Sidecar) []string {
	var out []string
	for _, ic := range init {
		if ic.Image != "" {
			out = append(out, ic.Image)
		}
	}
	for _, sc := range sidecars {
		out = append(out, sc.Image)
	}
	return out
}

// helperContentGated reports whether a rule about the image's content can refuse a helper, so
// the tag has to become the digest that was checked. An unreadable policy counts as one.
func (rt *Router) helperContentGated(ctx context.Context, set policy.Set, app string) bool {
	for _, id := range []string{policy.RuleRequireSignature, policy.RuleProvenanceCommit} {
		if m := set[id].Mode; m == policy.ModeEnforce || m == policy.ModeRequire {
			return true
		}
	}
	mode, _, err := rt.signatureGate().Effective(ctx, app)
	return err != nil || mode == imagesig.ModeEnforce
}

// pinHelperImage resolves the tag of candidate's image to a digest, so what is verified is what runs.
func (rt *Router) pinHelperImage(ctx context.Context, candidate store.DesiredService) (string, error) {
	image := candidate.Image
	if docker.ImageDigestOf(image) != "" {
		return image, nil
	}
	if rt.imageResolver != nil {
		rctx, cancel := rt.imageCheckContext(ctx)
		defer cancel()
		auth, _ := rt.imageCheckLogin(rctx, candidate)
		res, err := rt.imageResolver.ResolveImage(rctx, image, auth, true)
		if err == nil && res.Digest != "" {
			return docker.PinImageRef(image, res.Digest), nil
		}
		rt.logger.Warn("api: helper image not resolved to a digest", slog.String("name", candidate.Name), slog.Any("error", err))
	}
	return "", fmt.Errorf("image %s: signature or provenance rules are enforced and its tag could not be resolved to a digest, use name@sha256:digest", image)
}

// withPinnedHelpers returns svc with every helper image in pins replaced. The lists are copied,
// since the caller's service may share them.
func withPinnedHelpers(svc store.DesiredService, pins map[string]string) store.DesiredService {
	svc.InitContainers, svc.Sidecars = slices.Clone(svc.InitContainers), slices.Clone(svc.Sidecars)
	for i := range svc.InitContainers {
		if p, ok := pins[svc.InitContainers[i].Image]; ok {
			svc.InitContainers[i].Image = p
		}
	}
	for i := range svc.Sidecars {
		if p, ok := pins[svc.Sidecars[i].Image]; ok {
			svc.Sidecars[i].Image = p
		}
	}
	return svc
}

// admitHelperImages runs every image not in stored through the gates an app image change takes:
// deploy policy, repository owner, signature and registry lookup. It returns svc with the images
// that were checked. False means a response was written.
func (rt *Router) admitHelperImages(w http.ResponseWriter, r *http.Request, svc store.DesiredService, stored []string) (store.DesiredService, bool) {
	ctx := r.Context()
	set, err := rt.effectivePolicy(ctx, svc.ProjectID, svc.EnvironmentID)
	if err != nil {
		rt.internalError(w, "api: helpers: load deploy policy", err, slog.String("name", svc.Name))
		return svc, false
	}
	gated := rt.helperContentGated(ctx, set, svc.Name)
	pins := map[string]string{}
	seen := slices.Clone(stored)
	for _, image := range helperImages(svc.InitContainers, svc.Sidecars) {
		if slices.Contains(seen, image) {
			continue
		}
		seen = append(seen, image)
		candidate := svc
		candidate.Image, candidate.ImageID, candidate.ImageIDRef = image, "", ""
		if gated {
			pinned, err := rt.pinHelperImage(ctx, candidate)
			if err != nil {
				writeError(w, http.StatusUnprocessableEntity, err.Error())
				return svc, false
			}
			pins[image] = pinned
			image, candidate.Image = pinned, pinned
		}
		if !rt.policyAdmit(w, r, candidate) {
			return svc, false
		}
		if st, msg := rt.checkRunImage(ctx, svc.Name, image); st != 0 {
			writeError(w, st, msg)
			return svc, false
		}
		if st, msg := rt.enforceImageSignatureFor(ctx, svc.Name, image); st != 0 {
			writeError(w, st, msg)
			return svc, false
		}
		if _, ok := rt.admitImage(w, r, svc, candidate); !ok {
			return svc, false
		}
	}
	return withPinnedHelpers(svc, pins), true
}

// AdmitHelperImages runs the same gates for a service a spec file deploy (webhook, git push,
// build) is about to save. Only rules about the image apply: the app's own rules are not about helpers.
// It returns svc with the images that were checked, which is what must be saved.
func (rt *Router) AdmitHelperImages(ctx context.Context, svc store.DesiredService, previewParent string) (store.DesiredService, error) {
	images := helperImages(svc.InitContainers, svc.Sidecars)
	if len(images) == 0 {
		return svc, nil
	}
	envID, err := rt.specPolicyEnvironment(ctx, svc, previewParent)
	if err != nil {
		return svc, err
	}
	all, err := rt.effectivePolicy(ctx, svc.ProjectID, envID)
	if err != nil {
		return svc, fmt.Errorf("load deploy policy: %w", err)
	}
	rules := policy.Set{}
	for _, id := range imagePolicyRules {
		if r, ok := all[id]; ok {
			rules[id] = r
		}
	}
	ctx = imagesig.WithProjectID(ctx, svc.ProjectID)
	gated := rt.helperContentGated(ctx, rules, svc.Name)
	pins := map[string]string{}
	slices.Sort(images)
	for _, image := range slices.Compact(images) {
		if err := validateImageReference(image); err != nil {
			return svc, fmt.Errorf("image %s: %w", image, err)
		}
		candidate := svc
		candidate.Image, candidate.ImageID, candidate.ImageIDRef = image, "", ""
		if gated {
			pinned, err := rt.pinHelperImage(ctx, candidate)
			if err != nil {
				return svc, err
			}
			pins[image] = pinned
			image, candidate.Image = pinned, pinned
		}
		subject := policy.Subject{Image: image, Signature: rt.signatureVerdict(ctx, rules, image), Provenance: rt.provenanceVerdict(ctx, rules, candidate)}
		if blocking := policy.Blocking(rt.evaluatePolicy(ctx, svc.Name, rules, subject)); len(blocking) > 0 {
			return svc, fmt.Errorf("image %s: blocked by deploy policy: %s", image, blocking[0].Message)
		}
		if st, msg := rt.checkRunImage(ctx, svc.Name, image); st != 0 {
			return svc, fmt.Errorf("image %s: %s", image, msg)
		}
		if st, msg := rt.enforceImageSignatureFor(ctx, svc.Name, image); st != 0 {
			return svc, fmt.Errorf("image %s: %s", image, msg)
		}
		if _, found := rt.checkImageExists(ctx, store.DesiredService{}, candidate); !found {
			return svc, fmt.Errorf("image %s was not found in its registry: check the name and tag", image)
		}
	}
	return withPinnedHelpers(svc, pins), nil
}

// specPolicyEnvironment is the app's environment, or the project default a first deploy lands in. A preview
// is tagged with its environment only after it deployed, so that one is named from the app it copies.
func (rt *Router) specPolicyEnvironment(ctx context.Context, svc store.DesiredService, previewParent string) (string, error) {
	if previewParent != "" {
		return previewTierEnvironmentID(previewParent), nil
	}
	row, err := rt.apps.GetDesiredService(ctx, svc.Name)
	if err == nil {
		return row.EnvironmentID, nil
	}
	if !errors.Is(err, store.ErrServiceNotFound) {
		return "", fmt.Errorf("load app environment: %w", err)
	}
	s, ok := rt.defaultEnvStore()
	if !ok || svc.ProjectID == "" {
		return "", nil
	}
	id, err := s.DefaultEnvironmentID(ctx, svc.ProjectID)
	if err != nil {
		return "", fmt.Errorf("load default environment: %w", err)
	}
	return id, nil
}

func (rt *Router) loadHelperApp(ctx context.Context, w http.ResponseWriter, name string) (*store.DesiredService, bool) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(ctx, w, name)
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: helpers: load app", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// handleGetAppHelpersConfig answers GET /api/v1/apps/{name}/helpers.
func (rt *Router) handleGetAppHelpersConfig(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loadHelperApp(r.Context(), w, r.PathValue("name"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, helpersConfigOf(svc))
}

// handleSetAppHelpers answers PUT /api/v1/apps/{name}/helpers. It changes what
// runs, so it takes the same gates as an image change, then restarts the app.
func (rt *Router) handleSetAppHelpers(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseK8sTargetLocalAction(w, r, name, "add helper containers to") || rt.refuseStaticSiteAction(w, r, name, "add helpers to") || rt.refuseIfProtected(w, r, name) {
		return
	}
	var cfg appHelpersConfig
	if err := decodeJSONBody(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	defer lockAppName(name)()
	svc, ok := rt.loadHelperApp(r.Context(), w, name)
	if !ok || refuseBuildOnly(w, *svc) {
		return
	}
	stored := helperImages(svc.InitContainers, svc.Sidecars)
	if err := applyHelpersConfig(svc, cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) || rt.refuseIfEmergencyLocked(w, r) || !rt.directDeployGate(w, r, name) {
		return
	}
	admitted, ok := rt.admitHelperImages(w, r, *svc, stored)
	if !ok {
		return
	}
	contractDone, ok := rt.envContractWriteGuardService(w, r, svc, &admitted)
	if !ok {
		return
	}
	svc = &admitted
	if !svc.Suspended && rt.refuseRestartNow(w, r, *svc) {
		return
	}
	withHelpers := func(fresh store.DesiredService) store.DesiredService {
		fresh.InitContainers, fresh.Sidecars = admitted.InitContainers, admitted.Sidecars
		return fresh
	}
	if _, err := store.SaveRebased(r.Context(), admitted, rt.apps.GetDesiredService, rt.apps.SaveDesiredService, withHelpers); err != nil {
		rt.internalError(w, "api: helpers: save app", err, slog.String("name", name))
		return
	}
	contractDone()
	if !svc.Suspended && !rt.restartAfterWrite(w, r, name, "helpers saved") {
		return
	}
	writeJSON(w, http.StatusOK, helpersConfigOf(svc))
}
