package store

import (
	"context"
	"fmt"
)

// ImageBuiltHere reports whether a deploy built ref on this control plane, so no registry has it.
func (db *DB) ImageBuiltHere(ctx context.Context, ref string) (bool, error) {
	var found bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM desired_services WHERE image = ? AND image_id_ref = ? AND image_id != '')
			OR EXISTS (SELECT 1 FROM deploy_attempts WHERE image = ? AND digest_reason = ?)
	`, ref, ref, ref, DigestReasonLocalBuild).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("store: look up build of image %q: %w", ref, err)
	}
	return found, nil
}
