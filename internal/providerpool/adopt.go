package providerpool

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/provision"
)

// Adoption outcomes.
const (
	StatusAdopted         = "adopted"
	StatusPendingHostKey  = "pending_host_key"
	StatusFailed          = "failed"
	StatusCancelled       = "cancelled"
	defaultAdoptUser      = "root"
	defaultAdoptSSHPort   = 22
	auditStepStarted      = "started"
	auditStepHostKey      = "host_key"
	auditStepKeyInstalled = "key_installed"
	auditStepProvision    = "provision"
	auditStepLinked       = "linked"
	auditStepKeyRemoved   = "key_removed"
	auditStepFinished     = "finished"
)

// Adoption errors callers map to answers.
var (
	ErrNotRunning       = errors.New("providerpool: the machine is not running")
	ErrAlreadyNode      = errors.New("providerpool: the machine already backs a node")
	ErrAmbiguousNode    = errors.New("providerpool: several nodes share this machine address")
	ErrNoAddress        = errors.New("providerpool: the machine has no public address")
	ErrKeyNotInstalled  = errors.New("providerpool: this provider cannot install the adoption key, add it to the machine first")
	ErrHostKeyMismatch  = errors.New("providerpool: the confirmed host key does not match what the machine presents")
	ErrAdoptUnavailable = errors.New("providerpool: adoption is not available on this install")
)

// HostKey is one host key the machine presented.
type HostKey struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

// Actor names who asked, for the audit trail.
type Actor struct {
	Type string
	ID   string
	Name string
}

// AdoptRequest describes one machine to bring in as a node.
type AdoptRequest struct {
	AccountID string
	Provider  string
	MachineID string
	Actor     Actor
	// Name is the node name; empty derives it from the machine name.
	Name     string
	Username string
	Port     int
	Role     string
	// ControlPlaneAddr is where the new agent dials back.
	ControlPlaneAddr string
	// HostKey is the fingerprint the user confirmed; empty makes the run stop at the pending state.
	HostKey string
	// KeyInstalled says the user put the adoption key on the machine, for drivers that cannot.
	KeyInstalled bool
}

// AdoptResult is what happened to one machine. It never carries a key or a token.
type AdoptResult struct {
	Status      string    `json:"status"`
	AccountID   string    `json:"account_id"`
	MachineID   string    `json:"machine_id"`
	Name        string    `json:"name,omitempty"`
	NodeID      string    `json:"node_id,omitempty"`
	ProvisionID string    `json:"provision_id,omitempty"`
	HostKeys    []HostKey `json:"host_keys,omitempty"`
	KeyAdded    bool      `json:"key_added,omitempty"`
	KeyRemoved  bool      `json:"key_removed,omitempty"`
	// PublicKey is set only when the user has to install the key by hand.
	PublicKey string   `json:"public_key,omitempty"`
	Error     string   `json:"error,omitempty"`
	NextStep  string   `json:"next_step,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

// ProvisionJob is what the SSH install path receives. PrivateKey stays inside the process.
type ProvisionJob struct {
	Host             string
	Port             int
	Username         string
	PrivateKey       string
	HostKey          string
	Name             string
	Role             string
	ControlPlaneAddr string
	// Progress is told the provisioning row id as soon as it exists.
	Progress func(provisionID string)
}

// ProvisionOutcome is the finished install.
type ProvisionOutcome struct {
	ProvisionID string
	NodeID      string
}

// AdoptLink is the row written once the node exists.
type AdoptLink struct {
	NodeID    string
	AccountID string
	Provider  string
	MachineID string
	State     string
}

// AuditStep is one audit row; Detail never holds a key or token.
type AuditStep struct {
	Actor     Actor
	Step      string
	AccountID string
	MachineID string
	Detail    map[string]string
}

// Adopter runs the adoption of a machine, with every effect injected.
type Adopter struct {
	Inv       *Inventory
	Keys      *Keyring
	Scan      func(ctx context.Context, host string, port int) ([]HostKey, error)
	Provision func(ctx context.Context, job ProvisionJob) (ProvisionOutcome, error)
	SaveLink  func(ctx context.Context, l AdoptLink) error
	Audit     func(ctx context.Context, s AuditStep)
	// RemoveKey reads the runtime setting on every run.
	RemoveKey func(ctx context.Context) bool
	// ScanTimeout bounds the credential free host key scan.
	ScanTimeout func(ctx context.Context) time.Duration
}

func (a *Adopter) audit(ctx context.Context, r AdoptRequest, step string, detail map[string]string) {
	// ref: 149538c9d9b7
	if a.Audit != nil {
		a.Audit(ctx, AuditStep{Actor: r.Actor, Step: step, AccountID: r.AccountID, MachineID: r.MachineID, Detail: detail})
	}
}

// Precheck refuses a machine that cannot be adopted, before anything is changed.
func (a *Adopter) Precheck(ctx context.Context, accountID, machineID string) (Machine, error) {
	if a == nil || a.Inv == nil || a.Keys == nil || a.Provision == nil || a.Scan == nil || a.SaveLink == nil {
		return Machine{}, ErrAdoptUnavailable
	}
	m, err := a.Inv.Get(ctx, accountID, machineID, false)
	if err != nil {
		return Machine{}, err
	}
	switch {
	case m.State != string(provision.InstanceStateRunning):
		return m, fmt.Errorf("%w: it is %s, start it first", ErrNotRunning, ifEmpty(m.State, "in an unknown state"))
	case m.Ambiguous:
		return m, ErrAmbiguousNode
	case m.Node != nil:
		return m, fmt.Errorf("%w (%s)", ErrAlreadyNode, m.Node.Name)
	case machineHost(m) == "":
		return m, ErrNoAddress
	}
	return m, nil
}

func machineHost(m Machine) string {
	if m.IPv4 != "" {
		return m.IPv4
	}
	return m.IPv6
}

func ifEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// DefaultNodeName turns a machine name into a valid node name.
func DefaultNodeName(name, id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	n := strings.Trim(b.String(), "-")
	if n == "" || n[0] < 'a' || n[0] > 'z' {
		n = "vm-" + n
	}
	if n == "vm-" {
		n = "vm-" + strings.ToLower(id)
	}
	return strings.Trim(n, "-")
}

func matchHostKey(keys []HostKey, want string) bool {
	for _, k := range keys {
		if k.Fingerprint == want {
			return true
		}
	}
	return false
}

// Adopt runs one machine through the steps. It stops with the pending state until the user
// confirmed a host key, and never touches the machine before that.
func (a *Adopter) Adopt(ctx context.Context, req AdoptRequest) (AdoptResult, error) {
	res := AdoptResult{AccountID: req.AccountID, MachineID: req.MachineID, Status: StatusFailed}
	m, err := a.Precheck(ctx, req.AccountID, req.MachineID)
	if err != nil {
		return a.fail(ctx, req, res, "check", err, "Fix the machine state and adopt again.")
	}
	req = withDefaults(req, m)
	res.Name = req.Name
	a.audit(ctx, req, auditStepStarted, map[string]string{"name": req.Name})

	host := machineHost(m)
	scanCtx := ctx
	if t := a.scanTimeout(ctx); t > 0 {
		var cancel context.CancelFunc
		scanCtx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	keys, err := a.Scan(scanCtx, host, req.Port)
	if err != nil {
		return a.fail(ctx, req, res, "host key scan", err, "Check that SSH is reachable on the machine, then adopt again.")
	}
	res.HostKeys = keys
	if req.HostKey == "" {
		res.Status = StatusPendingHostKey
		res.NextStep = "Compare the fingerprint with the machine console, then adopt again with the fingerprint you trust."
		a.audit(ctx, req, auditStepHostKey, map[string]string{"result": "pending"})
		return res, nil
	}
	if !matchHostKey(keys, req.HostKey) {
		a.audit(ctx, req, auditStepHostKey, map[string]string{"result": "mismatch"})
		return a.fail(ctx, req, res, "host key", ErrHostKeyMismatch, "Nothing was changed on the machine. Check the fingerprint, or the machine may have been tampered with.")
	}
	a.audit(ctx, req, auditStepHostKey, map[string]string{"result": "confirmed"})

	pub, err := a.Keys.PublicKey(ctx)
	if err != nil {
		return a.fail(ctx, req, res, "adoption key", err, "Configure a master key for secret storage, then adopt again.")
	}
	added, err := a.installKey(ctx, req, pub, &res)
	if err != nil {
		return a.fail(ctx, req, res, "key install", err, res.NextStep)
	}
	res.KeyAdded = added
	if added {
		a.audit(ctx, req, auditStepKeyInstalled, nil)
	}

	out, perr := a.provision(ctx, req, host)
	res.ProvisionID = out.ProvisionID
	if perr == nil {
		res.NodeID = out.NodeID
		perr = a.SaveLink(context.WithoutCancel(ctx), AdoptLink{NodeID: out.NodeID, AccountID: req.AccountID, Provider: req.Provider, MachineID: req.MachineID, State: m.State})
		if perr != nil {
			perr = fmt.Errorf("the node joined but the machine link was not saved: %w", perr)
		} else {
			a.audit(ctx, req, auditStepLinked, map[string]string{"node_id": out.NodeID})
		}
	}
	// The key goes away after success or failure so the access is never left behind.
	a.dropKey(ctx, req, pub, added, &res)
	if perr != nil {
		next := "Open the provisioning log, fix the cause, then adopt again. The machine was not linked."
		if res.NodeID != "" {
			next = "Link the node to the machine again by adopting it, or remove the node."
		}
		return a.fail(ctx, req, res, "install", perr, next)
	}
	res.Status = StatusAdopted
	a.audit(ctx, req, auditStepFinished, map[string]string{"status": res.Status})
	return res, nil
}

func withDefaults(req AdoptRequest, m Machine) AdoptRequest {
	if req.Name == "" {
		req.Name = DefaultNodeName(m.Name, m.ID)
	}
	if req.Username == "" {
		req.Username = defaultAdoptUser
	}
	if req.Port == 0 {
		req.Port = defaultAdoptSSHPort
	}
	return req
}

func (a *Adopter) scanTimeout(ctx context.Context) time.Duration {
	if a.ScanTimeout == nil {
		return 0
	}
	return a.ScanTimeout(ctx)
}

// installKey puts the public key on the machine; it reports whether this run added it.
func (a *Adopter) installKey(ctx context.Context, req AdoptRequest, pub string, res *AdoptResult) (bool, error) {
	im, err := a.Inv.src.Resolve(ctx, req.AccountID)
	if err != nil {
		return false, err
	}
	ki, ok := im.(provision.KeyInstaller)
	if !ok {
		if req.KeyInstalled {
			return false, nil
		}
		res.PublicKey = pub
		res.NextStep = "Add this public key to the machine for the SSH user, then adopt again and confirm the key is installed."
		return false, ErrKeyNotInstalled
	}
	have, err := ki.ListSSHKeys(ctx, req.MachineID)
	if err != nil {
		return false, err
	}
	for _, k := range have {
		if sameKey(k.Key, pub) {
			return false, nil
		}
	}
	if err := ki.AddSSHKey(ctx, req.MachineID, pub); err != nil {
		res.NextStep = "The provider refused the key. Check the account token, or add the public key by hand."
		return false, err
	}
	return true, nil
}

func sameKey(a, b string) bool {
	fa, fb := strings.Fields(a), strings.Fields(b)
	return len(fa) >= 2 && len(fb) >= 2 && fa[0] == fb[0] && fa[1] == fb[1]
}

func (a *Adopter) provision(ctx context.Context, req AdoptRequest, host string) (ProvisionOutcome, error) {
	priv, err := a.Keys.PrivateKey(ctx)
	if err != nil {
		return ProvisionOutcome{}, err
	}
	var seen string
	out, err := a.Provision(ctx, ProvisionJob{
		Host: host, Port: req.Port, Username: req.Username, PrivateKey: priv, HostKey: req.HostKey,
		Name: req.Name, Role: req.Role, ControlPlaneAddr: req.ControlPlaneAddr,
		Progress: func(id string) { seen = id },
	})
	if out.ProvisionID == "" {
		out.ProvisionID = seen
	}
	a.audit(ctx, req, auditStepProvision, map[string]string{"ok": fmt.Sprint(err == nil), "provision_id": out.ProvisionID})
	return out, err
}

// dropKey removes the key this run added, when the setting says so. A failure is a warning, not a stop.
func (a *Adopter) dropKey(ctx context.Context, req AdoptRequest, pub string, added bool, res *AdoptResult) {
	if !added || a.RemoveKey == nil || !a.RemoveKey(ctx) {
		return
	}
	im, err := a.Inv.src.Resolve(ctx, req.AccountID)
	ki, ok := im.(provision.KeyInstaller)
	if err == nil && ok {
		// The adoption may have been cancelled, the cleanup must still run.
		err = ki.RemoveSSHKey(context.WithoutCancel(ctx), req.MachineID, pub)
	} else if err == nil {
		err = errors.New("the provider cannot remove keys")
	}
	if err != nil {
		res.Warnings = append(res.Warnings, "The adoption key could not be removed from the machine, remove it by hand: "+err.Error())
		a.audit(ctx, req, auditStepKeyRemoved, map[string]string{"ok": "false"})
		return
	}
	res.KeyRemoved = true
	a.audit(ctx, req, auditStepKeyRemoved, map[string]string{"ok": "true"})
}

func (a *Adopter) fail(ctx context.Context, req AdoptRequest, res AdoptResult, stage string, err error, next string) (AdoptResult, error) {
	res.Status = StatusFailed
	res.Error = stage + ": " + err.Error()
	if res.NextStep == "" || next != "" {
		res.NextStep = next
	}
	a.audit(ctx, req, auditStepFinished, map[string]string{"status": StatusFailed, "stage": stage})
	return res, err
}
