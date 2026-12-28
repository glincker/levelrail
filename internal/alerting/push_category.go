package alerting

import "context"

// Push categories are the kinds of notice a user can turn off for their own browsers.
const (
	PushCategoryAlert    = "alert"
	PushCategoryDeploy   = "deploy"
	PushCategoryPipeline = "pipeline"
	PushCategoryForm     = "form"
	PushCategoryServer   = "server"
)

// PushCategories lists every category a user can mute.
var PushCategories = []string{PushCategoryAlert, PushCategoryDeploy, PushCategoryPipeline, PushCategoryForm, PushCategoryServer}

type pushCategoryKey struct{}

// WithPushCategory marks what kind of notice ctx carries.
func WithPushCategory(ctx context.Context, category string) context.Context {
	// ref: 9af489dbb4ee
	return context.WithValue(ctx, pushCategoryKey{}, category)
}

// PushCategoryOf is the marked category; unmarked root notices are about the server, the rest are alerts.
func PushCategoryOf(ctx context.Context, a PushAudience) string {
	if c, _ := ctx.Value(pushCategoryKey{}).(string); c != "" {
		return c
	}
	if a.RootOnly {
		return PushCategoryServer
	}
	return PushCategoryAlert
}
