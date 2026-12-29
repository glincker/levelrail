package apiclient

import "context"

// MigrationRehearsalList mirrors GET /api/v1/apps/{name}/migration-rehearsals.
type MigrationRehearsalList struct {
	Rehearsals []MigrationRehearsal `json:"rehearsals"`
	// Command is what a rehearsal runs by default, empty when the app has no migration command.
	Command       string   `json:"command,omitempty"`
	CommandSource string   `json:"command_source,omitempty"`
	Databases     []string `json:"databases"`
}

// ListMigrationRehearsals loads an app's runs, newest first.
func (c *Client) ListMigrationRehearsals(ctx context.Context, app string) (MigrationRehearsalList, error) {
	// ref: 41cff81c3634
	return getJSON[MigrationRehearsalList](ctx, c, rehearsalsPath(app))
}
