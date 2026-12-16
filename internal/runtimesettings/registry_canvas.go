package runtimesettings

// Caps on the per-user canvas drafts kept on the server.
const (
	KeyCanvasDraftMaxBytes    = "canvas.draft_max_bytes"
	KeyCanvasDraftMaxProjects = "canvas.draft_max_projects"
)

func init() {
	// ref: bb736c1de142
	registerLimit(Definition{
		Key: KeyCanvasDraftMaxBytes, Category: CategoryRetention, Default: "32768", Env: "LEVELRAIL_CANVAS_DRAFT_MAX_BYTES", Apply: ApplyLive,
		Title:       "Canvas: draft size (bytes)",
		Description: "Largest saved canvas draft for one project and one user, from 1024 to 262144 bytes. A bigger save is refused with HTTP 413. The next save uses a changed value.",
	}, 1024, 262144)
	registerLimit(Definition{
		Key: KeyCanvasDraftMaxProjects, Category: CategoryRetention, Default: "50", Env: "LEVELRAIL_CANVAS_DRAFT_MAX_PROJECTS", Apply: ApplyLive,
		Title:       "Canvas: drafts per user",
		Description: "Most projects one user may hold a saved canvas draft for, from 1 to 500. Starting a draft past the cap is refused with HTTP 409 until one is applied or discarded. The next save uses a changed value.",
	}, 1, 500)
}
