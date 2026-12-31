package runtimesettings

import (
	"errors"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Shared public GitHub App for device flow sign in. Empty hides the option.
const (
	KeyGitHubSharedClientID = "git.github_shared_client_id"
	KeyGitHubSharedAppSlug  = "git.github_shared_app_slug"
)

var gitHubSharedValue = lazyre.New(`^[A-Za-z0-9._-]{0,100}$`)

func gitHubSharedCheck(v string) error {
	// ref: 65659fc3c020
	if !gitHubSharedValue.MatchString(v) {
		return errors.New("use only letters, digits, dot, dash and underscore")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyGitHubSharedClientID, Category: CategorySecurity, Kind: KindString, Default: "",
		Env: "APP_GITHUB_SHARED_CLIENT_ID", Apply: ApplyLive, CheckValue: gitHubSharedCheck,
		Title:       "Shared GitHub App client ID",
		Description: "Client ID of a public GitHub App with device flow enabled, used to sign in with GitHub without registering an App. No client secret or private key is needed. Empty hides the option.",
	})
	Register(Definition{
		Key: KeyGitHubSharedAppSlug, Category: CategorySecurity, Kind: KindString, Default: "",
		Env: "APP_GITHUB_SHARED_APP_SLUG", Apply: ApplyLive, CheckValue: gitHubSharedCheck,
		Title:       "Shared GitHub App slug",
		Description: "URL name of the shared GitHub App, used to link to its installation page where repositories are granted.",
	})
}
