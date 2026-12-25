package apiclient

import (
	"context"
	"net/http"
)

// EnvNotes mirrors GET /api/v1/apps/{name}/env/notes.
type EnvNotes struct {
	Notes map[string]string `json:"notes"`
}

// EnvNote is one variable's note.
type EnvNote struct {
	Key  string `json:"key"`
	Note string `json:"note"`
}

// ListEnvNotes calls GET /api/v1/apps/{name}/env/notes.
func (c *Client) ListEnvNotes(ctx context.Context, app string) (EnvNotes, error) {
	return getJSON[EnvNotes](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/env/notes")
}

// SetEnvNote calls PUT /api/v1/apps/{name}/env/notes/{key}; an empty note removes it.
func (c *Client) SetEnvNote(ctx context.Context, app, key, note string) (EnvNote, error) {
	var out EnvNote
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(app)+"/env/notes/"+PathEscape(key), map[string]string{"note": note}, &out)
	return out, err
}
