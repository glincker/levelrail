package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/repofix"
)

// LanguageRuntime is one language or base system version an app uses.
type LanguageRuntime struct {
	Product   string   `json:"product"`
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Cycle     string   `json:"cycle"`
	Status    string   `json:"status"`
	EndsOn    string   `json:"ends_on,omitempty"`
	Expected  bool     `json:"expected,omitempty"`
	AtLeast   bool     `json:"at_least,omitempty"`
	Source    string   `json:"source"`
	Where     string   `json:"where"`
	DatesFrom string   `json:"dates_from"`
	Targets   []string `json:"targets"`
}

// LanguageApp is the versions of one app.
type LanguageApp struct {
	App      string            `json:"app"`
	Status   string            `json:"status"`
	Runtimes []LanguageRuntime `json:"runtimes"`
	Notes    []string          `json:"notes"`
}

// LanguageFleet is the versions of every app the caller can read.
type LanguageFleet struct {
	Items     []LanguageApp `json:"items"`
	Expired   int           `json:"expired"`
	Ending    int           `json:"ending"`
	Unknown   int           `json:"unknown"`
	CheckedOn string        `json:"checked_on"`
	Stale     bool          `json:"stale"`
	MaxPick   int           `json:"max_pick"`
}

// LanguageFile is one file of a version change.
type LanguageFile struct {
	Path string             `json:"path"`
	Diff []repofix.DiffLine `json:"diff"`
}

// LanguageKept is a place that pins an old version and is left for the user.
type LanguageKept struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// LanguageImageHint is a newer tag to use by hand.
type LanguageImageHint struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// LanguageChange is the change that moves one product to a newer version.
type LanguageChange struct {
	Product string              `json:"product"`
	From    string              `json:"from"`
	To      string              `json:"to"`
	Major   bool                `json:"major"`
	Warning string              `json:"warning,omitempty"`
	Reason  string              `json:"reason,omitempty"`
	Repo    string              `json:"repo,omitempty"`
	Base    string              `json:"base,omitempty"`
	Files   []LanguageFile      `json:"files"`
	Kept    []LanguageKept      `json:"kept"`
	Images  []LanguageImageHint `json:"images"`
	Digest  string              `json:"digest,omitempty"`
}

// LanguageVersion is one app's versions and the change for an old one.
type LanguageVersion struct {
	LanguageApp
	CheckedOn string          `json:"checked_on"`
	Stale     bool            `json:"stale"`
	Change    *LanguageChange `json:"change,omitempty"`
}

// LanguagePullRequest is the outcome of opening the reviewed change.
type LanguagePullRequest struct {
	PullRequest GitPullRequest `json:"pull_request"`
	CommitSHA   string         `json:"commit_sha,omitempty"`
	Branch      string         `json:"branch"`
	AlreadyOpen bool           `json:"already_open"`
}

func languageVersionPath(name string) string {
	// ref: 93f90f35dca2
	return "/api/v1/apps/" + PathEscape(name) + "/language-version"
}

// ListLanguageVersions calls GET /api/v1/updates/language-versions.
func (c *Client) ListLanguageVersions(ctx context.Context) (LanguageFleet, error) {
	return getJSON[LanguageFleet](ctx, c, "/api/v1/updates/language-versions")
}

// GetLanguageVersion calls GET /api/v1/apps/{name}/language-version.
func (c *Client) GetLanguageVersion(ctx context.Context, name, product, to string) (LanguageVersion, error) {
	q := url.Values{}
	if product != "" {
		q.Set("product", product)
	}
	if to != "" {
		q.Set("to", to)
	}
	path := languageVersionPath(name)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[LanguageVersion](ctx, c, path)
}

// OpenLanguagePullRequest calls POST /api/v1/apps/{name}/language-version/pull-request.
func (c *Client) OpenLanguagePullRequest(ctx context.Context, name string, change LanguageChange) (LanguagePullRequest, error) {
	var out LanguagePullRequest
	body := map[string]string{"product": change.Product, "to": change.To, "digest": change.Digest}
	err := c.do(ctx, http.MethodPost, languageVersionPath(name)+"/pull-request", body, &out)
	return out, err
}
