package apiclient

import (
	"context"
	"net/http"
	"time"
)

// EncryptionKeyFix mirrors internal/api's encryptionKeyFix.
type EncryptionKeyFix struct {
	Kind string `json:"kind"`
	App  string `json:"app,omitempty"`
}

// EncryptionKeyHint mirrors internal/api's encryptionKeyHint.
type EncryptionKeyHint struct {
	Code     string           `json:"code"`
	Severity string           `json:"severity"`
	Message  string           `json:"message"`
	Fix      EncryptionKeyFix `json:"fix"`
}

// AppKeyStatus mirrors internal/api's appKeyResource.
type AppKeyStatus struct {
	App        string     `json:"app"`
	CreatedAt  time.Time  `json:"created_at"`
	RotatedAt  *time.Time `json:"rotated_at,omitempty"`
	AgeDays    int        `json:"age_days"`
	ValueCount int        `json:"value_count"`
	Overdue    bool       `json:"overdue"`
}

// MasterKeyStatus mirrors internal/api's masterKeyStatusResource.
type MasterKeyStatus struct {
	Configured bool       `json:"configured"`
	RotatedAt  *time.Time `json:"rotated_at,omitempty"`
	AgeDays    *int       `json:"age_days,omitempty"`
	Overdue    bool       `json:"overdue"`
}

// KeyPolicy mirrors internal/api's keyPolicyResource.
type KeyPolicy struct {
	MaxKeyAgeDays   int        `json:"max_key_age_days"`
	RemindEveryDays int        `json:"remind_every_days"`
	LastRemindedAt  *time.Time `json:"last_reminded_at,omitempty"`
}

// KeyRotationRun mirrors internal/api's rotationRunResource.
type KeyRotationRun struct {
	ID         string     `json:"id"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Total      int        `json:"total"`
	Done       int        `json:"done"`
	Failed     int        `json:"failed"`
	Actor      string     `json:"actor,omitempty"`
}

// EncryptionKeysStatus mirrors internal/api's encryptionKeysResource.
type EncryptionKeysStatus struct {
	MasterKey MasterKeyStatus     `json:"master_key"`
	Apps      []AppKeyStatus      `json:"apps"`
	Policy    KeyPolicy           `json:"policy"`
	LastRun   *KeyRotationRun     `json:"last_run,omitempty"`
	Hints     []EncryptionKeyHint `json:"hints"`
}

// RotateDEKFailure mirrors internal/api's rotateDEKFailure.
type RotateDEKFailure struct {
	App    string `json:"app"`
	Reason string `json:"reason"`
}

// RotateDEKResult mirrors internal/api's rotateDEKResponse.
type RotateDEKResult struct {
	App         string             `json:"app,omitempty"`
	Values      int                `json:"values,omitempty"`
	RotatedAt   *time.Time         `json:"rotated_at,omitempty"`
	RunID       string             `json:"run_id,omitempty"`
	Resumed     bool               `json:"resumed,omitempty"`
	Total       int                `json:"total,omitempty"`
	Rotated     int                `json:"rotated,omitempty"`
	Skipped     int                `json:"skipped,omitempty"`
	FailedCount int                `json:"failed_count,omitempty"`
	Failed      []RotateDEKFailure `json:"failed,omitempty"`
	Complete    bool               `json:"complete"`
}

type rotateDEKRequest struct {
	Service string       `json:"service,omitempty"`
	All     bool         `json:"all,omitempty"`
	StepUp  *StepUpProof `json:"step_up,omitempty"`
}

// KeyPolicyUpdate sets the maximum key age policy; nil fields stay unchanged.
type KeyPolicyUpdate struct {
	MaxKeyAgeDays   *int `json:"max_key_age_days,omitempty"`
	RemindEveryDays *int `json:"remind_every_days,omitempty"`
}

// GetEncryptionKeys calls GET /api/v1/system/encryption-keys.
func (c *Client) GetEncryptionKeys(ctx context.Context) (EncryptionKeysStatus, error) {
	return getJSON[EncryptionKeysStatus](ctx, c, "/api/v1/system/encryption-keys")
}

// RotateDEK calls POST /api/v1/system/encryption-keys/rotate for one app, or
// every app when app is empty. It needs the token owner's step-up proof.
func (c *Client) RotateDEK(ctx context.Context, app string, proof *StepUpProof) (RotateDEKResult, error) {
	var out RotateDEKResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/encryption-keys/rotate", rotateDEKRequest{Service: app, All: app == "", StepUp: proof}, &out)
	return out, err
}

// UpdateKeyPolicy calls PUT /api/v1/system/encryption-keys/policy.
func (c *Client) UpdateKeyPolicy(ctx context.Context, upd KeyPolicyUpdate) (EncryptionKeysStatus, error) {
	var out EncryptionKeysStatus
	err := c.do(ctx, http.MethodPut, "/api/v1/system/encryption-keys/policy", upd, &out)
	return out, err
}

// KeyDrillNamespace mirrors secrets.DrillNamespace.
type KeyDrillNamespace struct {
	Namespace string `json:"namespace"`
	Total     int    `json:"total"`
	OK        int    `json:"ok"`
	Failed    int    `json:"failed"`
}

// KeyDrillCandidate mirrors secrets.DrillCandidate.
type KeyDrillCandidate struct {
	Fingerprint  string `json:"fingerprint"`
	SameAsActive bool   `json:"same_as_active"`
	Namespaces   int    `json:"namespaces"`
	Unwrapped    int    `json:"unwrapped"`
	RewrapOK     int    `json:"rewrap_ok"`
}

// KeyDrillReport mirrors secrets.DrillReport.
type KeyDrillReport struct {
	ActiveFingerprint    string              `json:"active_fingerprint"`
	Total                int                 `json:"total"`
	OK                   int                 `json:"ok"`
	Failed               int                 `json:"failed"`
	Namespaces           []KeyDrillNamespace `json:"namespaces"`
	FailedNames          []string            `json:"failed_names"`
	FailedNamesTruncated bool                `json:"failed_names_truncated,omitempty"`
	Candidate            *KeyDrillCandidate  `json:"candidate,omitempty"`
}

// KeyEscrowReport mirrors secrets.EscrowReport.
type KeyEscrowReport struct {
	Path              string `json:"path"`
	Exists            bool   `json:"exists"`
	Readable          bool   `json:"readable"`
	Fingerprint       string `json:"fingerprint,omitempty"`
	ActiveFingerprint string `json:"active_fingerprint"`
	Match             bool   `json:"match"`
	Problem           string `json:"problem,omitempty"`
}

type keyDrillRequest struct {
	CandidateKeyFile string       `json:"candidate_key_file,omitempty"`
	StepUp           *StepUpProof `json:"step_up,omitempty"`
}

// KeyDrill calls POST /api/v1/system/encryption-keys/drill. It needs the token owner's step-up proof.
func (c *Client) KeyDrill(ctx context.Context, candidateKeyFile string, proof *StepUpProof) (KeyDrillReport, error) {
	var out KeyDrillReport
	err := c.do(ctx, http.MethodPost, "/api/v1/system/encryption-keys/drill", keyDrillRequest{CandidateKeyFile: candidateKeyFile, StepUp: proof}, &out)
	return out, err
}

type keyEscrowCheckRequest struct {
	Path   string       `json:"path,omitempty"`
	StepUp *StepUpProof `json:"step_up,omitempty"`
}

// KeyEscrowCheck calls POST /api/v1/system/encryption-keys/escrow-check; an empty path uses the server default. It needs the token owner's step-up proof.
func (c *Client) KeyEscrowCheck(ctx context.Context, path string, proof *StepUpProof) (KeyEscrowReport, error) {
	var out KeyEscrowReport
	err := c.do(ctx, http.MethodPost, "/api/v1/system/encryption-keys/escrow-check", keyEscrowCheckRequest{Path: path, StepUp: proof}, &out)
	return out, err
}
