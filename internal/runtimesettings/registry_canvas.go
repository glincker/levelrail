package runtimesettings

// Caps on the per-user canvas drafts and saved layouts kept on the server.
const (
	KeyCanvasDraftMaxBytes    = "canvas.draft_max_bytes"
	KeyCanvasDraftMaxProjects = "canvas.draft_max_projects"
	KeyCanvasLayoutMaxBytes   = "canvas.layout_max_bytes"
	KeyCanvasLayoutMaxNodes   = "canvas.layout_max_nodes"
	KeyCanvasLayoutCoordBound = "canvas.layout_coord_bound"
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
	registerLimit(Definition{
		Key: KeyCanvasLayoutMaxBytes, Category: CategoryRetention, Default: "65536", Env: "LEVELRAIL_CANVAS_LAYOUT_MAX_BYTES", Apply: ApplyLive,
		Title:       "Canvas: saved layout size (bytes)",
		Description: "Largest saved set of card positions for one user, project and view, from 1024 to 524288 bytes. A save that ends bigger is refused with HTTP 413. The next save uses a changed value.",
	}, 1024, 524288)
	registerLimit(Definition{
		Key: KeyCanvasLayoutMaxNodes, Category: CategoryRetention, Default: "500", Env: "LEVELRAIL_CANVAS_LAYOUT_MAX_NODES", Apply: ApplyLive,
		Title:       "Canvas: saved card positions",
		Description: "Most cards one saved layout may place, from 10 to 5000. A save that ends with more is refused with HTTP 413. The next save uses a changed value.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyCanvasLayoutCoordBound, Category: CategoryRetention, Default: "100000", Env: "LEVELRAIL_CANVAS_LAYOUT_COORD_BOUND", Apply: ApplyLive,
		Title:       "Canvas: largest card coordinate",
		Description: "Largest distance from the origin a saved card position may have on either axis, from 1000 to 10000000. A position past it is refused with HTTP 400. The next save uses a changed value.",
	}, 1000, 10000000)
}
