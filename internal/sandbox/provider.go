// Package sandbox drives hosted sandbox providers: short lived machines that always carry a delete time.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ProviderInstaBox is the only provider so far.
const ProviderInstaBox = "instabox"

// ManagedKey and ManagedValue tag the boxes created by this control plane.
const (
	ManagedKey   = "managed_by"
	ManagedValue = "levelrail"
)

var (
	// ErrKeyRejected means the provider refused the API key.
	ErrKeyRejected = errors.New("sandbox: the provider rejected the API key")
	// ErrForbidden means the key lacks a scope the call needs.
	ErrForbidden = errors.New("sandbox: the API key does not allow this")
	// ErrNotFound means the provider has no such box.
	ErrNotFound = errors.New("sandbox: no such box")
	// ErrRateLimited means either our own request limit or the provider's was hit.
	ErrRateLimited = errors.New("sandbox: too many requests, try again shortly")
	// ErrUnreachable means the provider could not be reached or failed.
	ErrUnreachable = errors.New("sandbox: the provider could not be reached")
	// ErrRejected means the provider refused the request; the wrapping error says why.
	ErrRejected = errors.New("sandbox: the provider refused the request")
	// ErrInvalid means the request was refused before reaching the provider.
	ErrInvalid = errors.New("sandbox: invalid request")
	// ErrLimit means the account already holds as many boxes as allowed.
	ErrLimit = errors.New("sandbox: box limit reached")
	// ErrNotOurs means the box was not created here and the caller did not confirm it.
	ErrNotOurs = errors.New("sandbox: this box was not created by Levelrail, confirm with its id to act on it")
	// ErrCardRequired means the provider wants a card on file first.
	ErrCardRequired = errors.New("sandbox: InstaBox needs a card before it creates boxes, add one at https://dashboard.instabox.sh/card (it is not charged)")
	// ErrTemplateNotAllowed means the plan cannot create from the template.
	ErrTemplateNotAllowed = errors.New("sandbox: this plan cannot create a box from that template")
	// ErrConcurrency means the plan runs no more boxes at once.
	ErrConcurrency = errors.New("sandbox: the plan runs no more boxes at once, pause or delete one")
	// ErrConflict means the box is busy or in the wrong state.
	ErrConflict = errors.New("sandbox: another operation is running on the box, or its state does not allow this")
	// ErrAllowanceEnded means the provider's early free allowance is over.
	ErrAllowanceEnded = errors.New("sandbox: InstaBox's early free allowance has ended, pause or delete a box, or upgrade at https://dashboard.instabox.sh/billing/plans")
	// ErrQuota means the provider's plan limit was reached; its message says which.
	ErrQuota = errors.New("sandbox: the InstaBox plan limit was reached")
	// ErrForkUnavailable means the provider cannot fork the box as it is.
	ErrForkUnavailable = errors.New("sandbox: InstaBox cannot fork this box now, resume it if paused, or save a snapshot and create from that")
	// ErrSnapshotNotOurs means the snapshot's source box is not known to be ours and the caller did not confirm it.
	ErrSnapshotNotOurs = errors.New("sandbox: this snapshot may not come from a box created by Levelrail, confirm with its id to start a box from it")
	// ErrConfirmSnapshot means a snapshot delete did not repeat its id.
	ErrConfirmSnapshot = errors.New("sandbox: confirm with the snapshot id to delete it")
	// ErrNotPrivate means a private port was asked for and the provider answered otherwise.
	ErrNotPrivate = errors.New("sandbox: the provider did not keep the port private")
)

// ProviderError is a refusal with the provider's own code.
type ProviderError struct {
	Code string
	// RetryAfter is in seconds; zero when the provider gave none.
	RetryAfter int
	Err        error
	Detail     string
}

func (e *ProviderError) Error() string {
	// ref: 23d8390da860
	s := e.Err.Error()
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	if e.RetryAfter > 0 {
		s += fmt.Sprintf(" (retry in %d seconds)", e.RetryAfter)
	}
	return s
}

func (e *ProviderError) Unwrap() error { return e.Err }

// Template is what a box can be made from, as the provider lists it.
type Template struct {
	ID          string
	Version     string
	Description string
	OS          string
	Default     bool
	Latest      bool
	Creatable   bool
	Hidden      bool
	Restricted  bool
	// Available and Reason are filled by the service for one account's plan.
	Available bool
	Reason    string
}

// Ref is the id@version form a create accepts.
func (t Template) Ref() string {
	if t.Version == "" {
		return t.ID
	}
	return t.ID + "@" + t.Version
}

// Logs is a box's console tail and its recent operations.
type Logs struct {
	State              string
	Console            string
	ConsoleTruncated   bool
	ConsoleUnavailable string
	Operations         []Operation
}

// Operation is one past change of a box.
type Operation struct {
	Type      string
	State     string
	Trigger   string
	ErrorCode string
	CreatedAt time.Time
}

// Box is one machine as the provider reports it.
type Box struct {
	ID        string
	Name      string
	State     string
	CreatedAt time.Time
	DeleteAt  time.Time
	Managed   bool
}

// Alive is true while the box still exists or is on its way to existing.
func (b Box) Alive() bool { return b.State != "deleted" && b.State != "deleting" }

// CreateSpec is what a new box is made from. TTLSeconds is always sent.
type CreateSpec struct {
	Name       string
	TTLSeconds int
	// TemplateID is id or id@version; empty takes the provider default.
	TemplateID string
	// SnapshotID starts the box from a snapshot instead of a template.
	SnapshotID string
}

// ForkSpec is what a fork gets of its own. TTLSeconds is always sent.
type ForkSpec struct {
	Name       string
	TTLSeconds int
}

// Snapshot is a saved box: its disks, not its memory.
type Snapshot struct {
	ID            string
	Name          string
	Status        string
	SourceBoxID   string
	CreatedAt     time.Time
	RootSizeBytes int64
	DataSizeBytes int64
}

// ExecResult is the outcome of one command.
type ExecResult struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	TimedOut  bool
	Truncated bool
}

// Port is a published port.
type Port struct {
	URL      string
	Access   string
	TokenURL string
	// Unpublished is set when a port asked to be private was not and has been taken down.
	Unpublished bool
	// Unconfirmed is set when the publish got no usable answer, so the port was closed again or may be open.
	Unconfirmed bool
}

// Plan is the account's plan and usage. It carries no identity of the account holder.
type Plan struct {
	Tier          string
	CardRequired  bool
	MaxBoxes      int
	MaxBoxVCPUs   int
	MaxBoxMemMiB  int
	MaxBoxDiskGiB int
	BoxesInUse    int
	CostUSD       float64
	CreditsUSD    float64
	RemainingUSD  float64
	PeriodEnd     string
	StartsIncl    int
	StartsUsed    int
}

// Provider is one account at a sandbox provider.
type Provider interface {
	Verify(ctx context.Context) (login string, err error)
	Plan(ctx context.Context) (Plan, error)
	Tier(ctx context.Context) (string, error)
	Templates(ctx context.Context) ([]Template, error)
	Pause(ctx context.Context, id string) (Box, error)
	Resume(ctx context.Context, id string) (Box, error)
	Logs(ctx context.Context, id string, tail int) (Logs, error)
	List(ctx context.Context) ([]Box, error)
	Create(ctx context.Context, spec CreateSpec) (Box, error)
	Get(ctx context.Context, id string) (Box, error)
	Exec(ctx context.Context, id, command string, timeoutSeconds int) (ExecResult, error)
	ExposePort(ctx context.Context, id string, port int, access string) (Port, error)
	ClosePort(ctx context.Context, id string, port int) error
	Delete(ctx context.Context, id string) error
	Fork(ctx context.Context, id string, spec ForkSpec) (Box, error)
	SaveSnapshot(ctx context.Context, box, name string) (Snapshot, error)
	Snapshots(ctx context.Context) ([]Snapshot, error)
	DeleteSnapshot(ctx context.Context, id string) error
}
