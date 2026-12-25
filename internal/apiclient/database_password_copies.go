package apiclient

import (
	"context"
	"net/http"
)

// DatabasePasswordCopy is one variable that holds the owner password itself instead of a link. It never carries a value.
type DatabasePasswordCopy struct {
	App string `json:"app"`
	// Key is empty for the secrets of an app that never shows them.
	Key string `json:"key"`
	// Source is where the app gets it: env, secret, project, environment or organization.
	Source string `json:"source"`
	// Field is the link that replaces it, empty when it can only be left.
	Field string `json:"field,omitempty"`
	// Reason says why it cannot be linked.
	Reason string `json:"reason,omitempty"`
}

// DatabasePasswordCopyRef names one variable of one app.
type DatabasePasswordCopyRef struct {
	App string `json:"app"`
	Key string `json:"key"`
}

// DatabasePasswordCopies is what a rotation would break, as far as the caller may see it.
type DatabasePasswordCopies struct {
	Database string                 `json:"database"`
	Copies   []DatabasePasswordCopy `json:"copies"`
	// Unchecked variables could not be read here. An empty key stands for the whole app.
	Unchecked []DatabasePasswordCopyRef `json:"unchecked"`
	// HeldApps would be restarted but are protected or have changes waiting for approval. Nothing rotates until they are not.
	HeldApps []string `json:"held_apps"`
	// Restricted means this caller cannot rotate, and gives no detail on purpose.
	Restricted bool   `json:"restricted"`
	PlanHash   string `json:"plan_hash"`
}

// DatabasePasswordCopyChoice says what to do with every copy of the plan before the rotation.
type DatabasePasswordCopyChoice struct {
	PlanHash string                    `json:"plan_hash"`
	Link     []DatabasePasswordCopyRef `json:"link"`
	Keep     []DatabasePasswordCopyRef `json:"keep"`
}

type databasePasswordCopiesRequest struct {
	StepUp *StepUpProof `json:"step_up,omitempty"`
}

// FindDatabasePasswordCopies calls POST /api/v1/databases/{name}/password-rotation/copies. It changes
// nothing and needs the same step-up proof as the rotation.
func (c *Client) FindDatabasePasswordCopies(ctx context.Context, name string, proof *StepUpProof) (DatabasePasswordCopies, error) {
	// ref: 88409f6fe9e2
	var out DatabasePasswordCopies
	err := c.do(ctx, http.MethodPost, databasePasswordRotationPath(name)+"/copies", databasePasswordCopiesRequest{StepUp: proof}, &out)
	return out, err
}
