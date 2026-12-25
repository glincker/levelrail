package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// UnsavedFolder is one folder an app wrote inside its container, outside every volume.
type UnsavedFolder struct {
	Path      string `json:"path"`
	Reason    string `json:"reason"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	AtLeast   bool   `json:"at_least"`
	LastWrite string `json:"last_write,omitempty"`
	Blocked   string `json:"blocked,omitempty"`
}

// KeepFolder is one folder and the new volume it goes to.
type KeepFolder struct {
	Path    string `json:"path"`
	Volume  string `json:"volume"`
	Reason  string `json:"reason"`
	Files   int    `json:"files"`
	Bytes   int64  `json:"bytes"`
	AtLeast bool   `json:"at_least"`
}

// KeepFilesRun is the record of one copy.
type KeepFilesRun struct {
	ID         string       `json:"id"`
	State      string       `json:"state"`
	Step       string       `json:"step"`
	Message    string       `json:"message,omitempty"`
	Folders    []KeepFolder `json:"folders"`
	StartedAt  string       `json:"started_at"`
	FinishedAt string       `json:"finished_at,omitempty"`
}

// UnsavedData is GET /api/v1/apps/{name}/unsaved-data.
type UnsavedData struct {
	App         string          `json:"app"`
	Status      string          `json:"status"`
	Code        string          `json:"code,omitempty"`
	Reason      string          `json:"reason,omitempty"`
	Summary     string          `json:"summary"`
	CheckedAt   string          `json:"checked_at,omitempty"`
	Bytes       int64           `json:"bytes"`
	AtLeast     bool            `json:"at_least"`
	Folders     []UnsavedFolder `json:"folders"`
	Blocked     []UnsavedFolder `json:"blocked"`
	OtherFiles  int             `json:"other_files"`
	AsideFiles  int             `json:"aside_files"`
	AsideIn     []string        `json:"aside_in"`
	Unchecked   int             `json:"unchecked"`
	CanKeep     bool            `json:"can_keep"`
	RefusedCode string          `json:"refused_code,omitempty"`
	Refused     string          `json:"refused,omitempty"`
	Run         *KeepFilesRun   `json:"run,omitempty"`
	// GiveUpHash confirms starting a held app without its files. Empty while that is not needed.
	GiveUpHash string `json:"give_up_hash,omitempty"`
}

// UnsavedDataItem is one app in the list of all apps. It names no folder.
type UnsavedDataItem struct {
	App       string `json:"app"`
	Status    string `json:"status"`
	Code      string `json:"code,omitempty"`
	Folders   int    `json:"folders"`
	Bytes     int64  `json:"bytes"`
	AtLeast   bool   `json:"at_least"`
	CheckedAt string `json:"checked_at,omitempty"`
}

// UnsavedDataFleet is GET /api/v1/storage/unsaved-data.
type UnsavedDataFleet struct {
	Items      []UnsavedDataItem `json:"items"`
	Found      int               `json:"found"`
	NotChecked int               `json:"not_checked"`
	Checking   bool              `json:"checking"`
}

// KeepVolume is one volume the app has today.
type KeepVolume struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// KeepNote is one thing to know before keeping the files.
type KeepNote struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// KeepDeclare is the text to add to the file an app deploys from.
type KeepDeclare struct {
	File string `json:"file"`
	Text string `json:"text"`
}

// KeepFilesPlan is what keeping the files will do.
type KeepFilesPlan struct {
	App         string          `json:"app"`
	Image       string          `json:"image"`
	Container   string          `json:"container"`
	Folders     []KeepFolder    `json:"folders"`
	VolumesNow  []KeepVolume    `json:"volumes_now"`
	Lost        []UnsavedFolder `json:"lost"`
	OtherFiles  int             `json:"other_files"`
	Pending     int             `json:"pending_changes"`
	PendingKeys []string        `json:"pending_keys"`
	NeedBytes   int64           `json:"need_bytes"`
	FreeBytes   int64           `json:"free_bytes"`
	Notes       []KeepNote      `json:"notes"`
	Declare     []KeepDeclare   `json:"declare"`
}

// KeepFilesPlanResult is a plan and the hash that confirms it.
type KeepFilesPlanResult struct {
	Plan KeepFilesPlan `json:"plan"`
	Hash string        `json:"plan_hash"`
}

// KeepFilesFolder picks one folder. An empty volume name takes the suggested one.
type KeepFilesFolder struct {
	Path   string `json:"path"`
	Volume string `json:"volume,omitempty"`
}

// KeepFilesRequest is POST /api/v1/apps/{name}/unsaved-data/keep's body.
type KeepFilesRequest struct {
	Folders     []KeepFilesFolder `json:"folders,omitempty"`
	LeaveOthers bool              `json:"leave_others,omitempty"`
	PlanHash    string            `json:"plan_hash"`
	// GiveUp starts a held app without its files. PlanHash is then the GiveUpHash that was read.
	GiveUp bool `json:"give_up,omitempty"`
}

func unsavedDataPath(app string) string { return "/api/v1/apps/" + PathEscape(app) + "/unsaved-data" }

// ListUnsavedData lists which apps keep files only in their container. refresh starts a new check.
func (c *Client) ListUnsavedData(ctx context.Context, refresh bool) (UnsavedDataFleet, error) {
	// ref: 61d6b3962b06
	path := "/api/v1/storage/unsaved-data"
	if refresh {
		path += "?refresh=true"
	}
	return getJSON[UnsavedDataFleet](ctx, c, path)
}

// GetUnsavedData reads one app's folders. refresh reads the container again.
func (c *Client) GetUnsavedData(ctx context.Context, app string, refresh bool) (UnsavedData, error) {
	path := unsavedDataPath(app)
	if refresh {
		path += "?refresh=true"
	}
	return getJSON[UnsavedData](ctx, c, path)
}

// PlanKeepFiles shows what keeping the files would do. It changes nothing.
func (c *Client) PlanKeepFiles(ctx context.Context, app string, req KeepFilesRequest) (KeepFilesPlanResult, error) {
	q := url.Values{}
	for _, f := range req.Folders {
		q.Add("path", f.Path)
		q.Add("volume", f.Volume)
	}
	if req.LeaveOthers {
		q.Set("leave_others", "true")
	}
	path := unsavedDataPath(app) + "/plan"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[KeepFilesPlanResult](ctx, c, path)
}

// KeepFiles starts the copy the plan hash confirms. Poll GetUnsavedData for the run.
func (c *Client) KeepFiles(ctx context.Context, app string, req KeepFilesRequest) (KeepFilesRun, error) {
	var out struct {
		Run KeepFilesRun `json:"run"`
	}
	err := c.do(ctx, http.MethodPost, unsavedDataPath(app)+"/keep", req, &out)
	return out.Run, err
}
