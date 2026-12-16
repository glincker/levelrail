package api

import "context"

type appIconStore interface {
	SetAppIcon(ctx context.Context, app, icon string) error
}
