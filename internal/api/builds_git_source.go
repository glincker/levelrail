package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ensureBuildGitSource connects req's repo as name's git source when the app
// has none, through connectGitSource and the same webhook registration the
// manual register action uses, so a create-with-repo app deploys on push.
// An existing source is never changed; a different repo only yields a note.
// It returns a short human note, empty when nothing needs saying.
func (rt *Router) ensureBuildGitSource(r *http.Request, name string, req triggerBuildRequest, buildType string) (string, *pushWebhookStatus) {
	if rt.gitSources == nil || rt.gitSourceSecrets == nil || req.RepoURL == "" || req.Ref == "" || buildType == spec.BuildImage {
		return "", nil
	}
	ctx := withRequestOrigin(r.Context(), r)
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err == nil && gs != nil {
		if sameRepoURL(gs.RepoURL, req.RepoURL) {
			return "", nil
		}
		return fmt.Sprintf("kept the app's existing git source %s: it differs from the built repository %s", redactURLCredentials(gs.RepoURL), redactURLCredentials(req.RepoURL)), nil
	}
	if !errors.Is(err, store.ErrGitSourceNotFound) {
		rt.logger.Warn("api: trigger build: load git source failed", slog.String("name", name), slog.String("error", err.Error()))
		return "", nil
	}
	if !rt.callerHasAbility(r, AbilityWriteSensitive) {
		return "the git source was not connected: connecting a repository needs write access to sensitive data", nil
	}

	btype, err := normalizeGitSourceBuildType(buildType)
	if err != nil {
		return "", nil
	}
	base, path, err := validateGitSourceBuildPaths(btype, req.Build.BaseDirectory, req.Build.Path)
	if err != nil || (btype == spec.BuildRailpack && path != "") {
		return "", nil
	}
	if err := validateGitSourceStaticBuild(name, btype, path, "", ""); err != nil {
		return "the git source was not connected: " + err.Error(), nil
	}
	if !gitsshkey.IsSSHURL(req.RepoURL) {
		if err := requireHTTPOrHTTPSScheme(req.RepoURL); err != nil {
			return "", nil
		}
	}
	spa := req.Build.StaticSPA
	result, err := rt.connectGitSource(ctx, name, connectGitSourceParams{
		RepoURL: req.RepoURL, Branch: req.Ref, BuildType: btype, BuildPath: path, BaseDirectory: base,
		StaticSPA: &spa, TriggerMode: spec.TriggerModePush,
	})
	if err != nil {
		rt.logger.Warn("api: trigger build: connect git source failed", slog.String("name", name), slog.String("error", err.Error()))
		return "the git source could not be connected: " + err.Error(), nil
	}
	if !result.Creating {
		return "", nil
	}
	saved, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return "", nil
	}
	note := "connected " + redactURLCredentials(req.RepoURL) + " as the app's git source"
	release, claimed := rt.claimWebhookRegistration(name)
	if !claimed {
		// A cleanup of an earlier app of this name may be removing the same hook. This state makes the
		// job that holds the claim register it once it is done.
		rt.recordWebhookRegistration(ctx, name, errWebhookNoPublicURL)
		return note + "; its push webhook is registered in the background", &pushWebhookStatus{Reason: "another change of this webhook is still running"}
	}
	defer func() {
		if release() {
			rt.autoRegisterWebhooks(ctx)
		}
	}()
	regErr := rt.registerGitSourceWebhook(ctx, name, *saved)
	rt.recordWebhookRegistration(ctx, name, regErr)
	if regErr != nil {
		rt.logger.Warn("api: trigger build: register git source webhook failed", slog.String("name", name), slog.String("error", regErr.Error()))
		return note + "; the push webhook was not registered: " + regErr.Error(), &pushWebhookStatus{Reason: regErr.Error(), NextStep: webhookNextStep(name, regErr)}
	}
	return note + " and registered its push webhook", &pushWebhookStatus{Registered: true}
}

// pushWebhookStatus is the structured result of registering the push webhook, so a client can
// say plainly that push-to-deploy is off and what turns it on.
type pushWebhookStatus struct {
	Registered bool   `json:"registered"`
	Reason     string `json:"reason,omitempty"`
	NextStep   string `json:"next_step,omitempty"`
}

func webhookNextStep(name string, err error) string {
	if errors.Is(err, errWebhookNoPublicURL) {
		return "set the public URL, then run: levelrail-cli apps git-source register-webhook " + name
	}
	return "connect a git provider and run: levelrail-cli apps git-source register-webhook " + name + ", or add the webhook by hand (levelrail-cli apps git-source webhook " + name + " prints its URL and secret)"
}
