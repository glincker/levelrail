package models

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// Errors returned by Service, distinguishable by callers to pick an
// HTTP status.
var (
	ErrInvalid            = errors.New("models: invalid request")
	ErrSecretsUnavailable = errors.New("models: no secrets master key is configured")
	ErrNodeNotFound       = errors.New("models: node not found")
)

var domainRe = lazyre.New(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// ServiceStore is the store surface Service uses. *store.DB satisfies it.
type ServiceStore interface {
	SaveModel(ctx context.Context, m store.Model) error
	GetModel(ctx context.Context, name string) (*store.Model, error)
	ListModels(ctx context.Context) ([]store.Model, error)
	DeleteModel(ctx context.Context, name string) error
	MarkModelDeleting(ctx context.Context, name string) error
	RotateModelAPIKey(ctx context.Context, name, hash, prefix string) error
	ListModelKeys(ctx context.Context, model string) ([]store.ModelKey, error)
	GetModelKey(ctx context.Context, model, id string) (*store.ModelKey, error)
	CreateModelKey(ctx context.Context, k store.ModelKey) error
	RevokeModelKey(ctx context.Context, model, id string, now time.Time) error
	RotateModelKey(ctx context.Context, model, oldID string, next store.ModelKey, graceUntil *time.Time, now time.Time) error
	ListModelUsage(ctx context.Context, model string, from, to time.Time) ([]store.ModelUsage, error)
	RestartModel(ctx context.Context, name string) error
	SetModelBenchmark(ctx context.Context, name, resultJSON string) error
	SetModelHFTokenSet(ctx context.Context, name string, set bool) error
	SetModelResidency(ctx context.Context, name, residency string, idleTTLSeconds int, now time.Time) error
	TouchModel(ctx context.Context, name string, at time.Time) error
	SleepModel(ctx context.Context, name string) error
	SetModelSwapGroup(ctx context.Context, name, group string) error
	ListModelsInSwapGroup(ctx context.Context, group string) ([]store.Model, error)
	GetConditions(ctx context.Context, controllerName string) ([]reconcile.Condition, error)
	GetConditionsForControllers(ctx context.Context, controllerNames []string) (map[string][]reconcile.Condition, error)
	GetNode(ctx context.Context, id string) (*store.Node, error)
	GetNodeGPU(ctx context.Context, nodeID string) (store.NodeGPU, bool, error)
	ListNodes(ctx context.Context) ([]store.Node, error)
	ListNodeGPUs(ctx context.Context) (map[string]store.NodeGPU, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// SecretWriter stores the HuggingFace token.
type SecretWriter interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	DeleteAll(ctx context.Context, serviceName string) error
}

// Service implements model management for the API, CLI and MCP surfaces.
type Service struct {
	store   ServiceStore
	secrets SecretWriter
	hosts   *HostResolver
	localID string

	onKeysChanged func()
	liveStats     func() map[string]int
	preflight     preflightDeps
	cache         cacheDeps
	engineMetrics EngineMetricsReader
	hostFacts     HostFactsFunc
	cpuPolicy     *CPUPolicy
	bench         benchDeps
	ep            *EndpointPlumbing
}

// NewService builds a Service. secrets may be nil (HuggingFace tokens
// are then rejected). localNodeID identifies the control plane's own node
// so its GPU snapshot is found under the local key.
func NewService(st ServiceStore, secrets SecretWriter, hosts *HostResolver, localNodeID string) *Service {
	return &Service{store: st, secrets: secrets, hosts: hosts, localID: localNodeID}
}

// CreateInput is a request to deploy a model.
type CreateInput struct {
	Spec    Spec
	NodeID  string
	Domain  string
	HFToken string
	// Residency is "always" (default) or "on_demand". IdleTTL 0 uses the
	// platform default.
	Residency string
	IdleTTL   time.Duration
	// SwapGroup is empty (no group) or a name shared by other models on
	// the same node/GPU; see store.Model.SwapGroup.
	SwapGroup string
	// Compute is "" or ComputeGPU (default) or ComputeCPU. CatalogID picks a
	// curated local model and implies ComputeCPU.
	Compute   string
	CatalogID string
	// CPUMilli and MemoryMiB are the CPU model caps, 0 for the defaults.
	CPUMilli  int
	MemoryMiB int
	// WeightsFile names the GGUF file of a custom repository.
	WeightsFile string
	// LicenseAck acknowledges the licence notice of a non-curated repository.
	LicenseAck bool
	// External registers a server Levelrail does not run; Spec.Name is the
	// only other field read.
	External *ExternalInput
}

// Created is the result of Create; APIKey is the plaintext, shown once.
type Created struct {
	Model  store.Model
	APIKey string
}

// NodeGPU returns the GPU snapshot of nodeID ("" or the local node ID is
// the control plane's host). known is false when the node has not
// reported yet.
func (s *Service) NodeGPU(ctx context.Context, nodeID string) (info gpu.Info, known bool, err error) {
	return s.nodeGPU(ctx, nodeID)
}

func (s *Service) nodeGPU(ctx context.Context, nodeID string) (gpu.Info, bool, error) {
	key := nodeID
	if nodeID == "" || nodeID == s.localID {
		key = store.LocalNodeGPUKey
	}
	g, ok, err := s.store.GetNodeGPU(ctx, key)
	return g.Info, ok, err
}

// SetLocalNodeID tells the service which node ID is the control plane's
// own host. Call once at startup before serving requests.
func (s *Service) SetLocalNodeID(id string) { s.localID = id }

// Create validates and stores a new model, returning its one-time API key.
func (s *Service) Create(ctx context.Context, in CreateInput) (Created, error) {
	if in.External != nil {
		return s.createExternal(ctx, in)
	}
	plan, err := s.planCPU(ctx, &in)
	if err != nil {
		return Created{}, err
	}
	if err := in.Spec.Validate(); err != nil {
		return Created{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if in.Spec.GPUCount == 0 && !plan.cpu {
		in.Spec.GPUCount = -1
	}
	residency, idleSecs, err := validateResidency(in.Residency, in.IdleTTL)
	if err != nil {
		return Created{}, err
	}
	swapGroup, err := validateSwapGroup(in.SwapGroup)
	if err != nil {
		return Created{}, err
	}
	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	if domain != "" && !domainRe.MatchString(domain) {
		return Created{}, fmt.Errorf("%w: domain %q is not a valid hostname", ErrInvalid, in.Domain)
	}
	if in.HFToken != "" && s.secrets == nil {
		return Created{}, ErrSecretsUnavailable
	}
	if in.NodeID == s.localID {
		in.NodeID = ""
	}
	if in.NodeID != "" {
		if _, err := s.store.GetNode(ctx, in.NodeID); errors.Is(err, store.ErrNodeNotFound) {
			return Created{}, ErrNodeNotFound
		} else if err != nil {
			return Created{}, fmt.Errorf("models: look up node: %w", err)
		}
	}
	if info, known, err := s.nodeGPU(ctx, in.NodeID); err != nil {
		return Created{}, fmt.Errorf("models: read node gpu: %w", err)
	} else if known && !info.Present && !plan.cpu {
		return Created{}, fmt.Errorf("%w: the selected node reports no NVIDIA GPU", ErrInvalid)
	}

	key, hash, prefix, err := NewAPIKey()
	if err != nil {
		return Created{}, err
	}
	m := store.Model{
		Name: in.Spec.Name, Engine: in.Spec.Engine, ModelRef: in.Spec.ModelRef, NodeID: in.NodeID,
		GPUCount: in.Spec.GPUCount, GPUDeviceIDs: in.Spec.GPUDeviceIDs, ContextLength: in.Spec.ContextLength,
		Quantization: in.Spec.Quantization, Domain: domain, APIKeyHash: hash, APIKeyPrefix: prefix,
		HFTokenSet: in.HFToken != "", Residency: residency, IdleTTLSeconds: idleSecs, SwapGroup: swapGroup,
	}
	plan.apply(&m)
	if residency == store.ResidencyOnDemand {
		m.LastActiveAt = time.Now().UTC()
	}
	if err := s.store.SaveModel(ctx, m); err != nil {
		return Created{}, err
	}
	if in.HFToken != "" {
		if err := s.secrets.SetValue(ctx, store.ModelSecretsKey(m.Name), hfTokenKey, in.HFToken); err != nil {
			_ = s.store.DeleteModel(ctx, m.Name)
			return Created{}, fmt.Errorf("models: store huggingface token: %w", err)
		}
	}
	saved, err := s.store.GetModel(ctx, m.Name)
	if err != nil {
		return Created{}, fmt.Errorf("models: reload model: %w", err)
	}
	return Created{Model: *saved, APIKey: key}, nil
}

// Delete tombstones the model; its controller removes the container and
// row.
func (s *Service) Delete(ctx context.Context, name string) error {
	if s.ep != nil {
		if _, err := s.ep.Store.GetInferenceEndpoint(ctx, name); err == nil {
			return s.deleteExternal(ctx, name)
		}
	}
	return s.store.MarkModelDeleting(ctx, name)
}

// Restart recreates the model's container.
func (s *Service) Restart(ctx context.Context, name string) error {
	return s.store.RestartModel(ctx, name)
}

// RotateKey replaces the model's "default" key at once, with no grace.
func (s *Service) RotateKey(ctx context.Context, name string) (string, error) {
	key, hash, prefix, err := NewAPIKey()
	if err != nil {
		return "", err
	}
	if err := s.store.RotateModelAPIKey(ctx, name, hash, prefix); err != nil {
		return "", err
	}
	s.keysChanged()
	return key, nil
}

// SetHFToken stores a new HuggingFace token and restarts the model so it
// takes effect.
func (s *Service) SetHFToken(ctx context.Context, name, token string) error {
	if s.secrets == nil {
		return ErrSecretsUnavailable
	}
	if _, err := s.store.GetModel(ctx, name); err != nil {
		return err
	}
	if err := s.secrets.SetValue(ctx, store.ModelSecretsKey(name), hfTokenKey, token); err != nil {
		return fmt.Errorf("models: store huggingface token: %w", err)
	}
	if err := s.store.SetModelHFTokenSet(ctx, name, true); err != nil {
		return err
	}
	return s.store.RestartModel(ctx, name)
}

// View is a model with its reconcile status and endpoint.
type View struct {
	Model   store.Model
	Ready   bool
	Reason  string
	Message string
	BaseURL string
	// SharesGPUWith is every other model in the same non-empty
	// SwapGroup on the same node, excluding this one.
	SharesGPUWith []string
	// Endpoint is set for external models.
	Endpoint *EndpointView
}

func (s *Service) view(m store.Model, conds []reconcile.Condition, peers []string) View {
	v := View{Model: m, BaseURL: s.hosts.BaseURL(m), Reason: "Pending", SharesGPUWith: peers}
	if m.Deleting {
		v.Reason = "Deleting"
		return v
	}
	for _, c := range conds {
		if c.Type == reconcile.ConditionTypeReady {
			v.Ready = c.Status == reconcile.ConditionTrue
			v.Reason, v.Message = c.Reason, c.Message
		}
	}
	return v
}

// swapGroupPeers returns every other model's name sharing m's own
// SwapGroup and NodeID, or nil when m has no group.
func swapGroupPeers(m store.Model, all []store.Model) []string {
	if m.SwapGroup == "" {
		return nil
	}
	var peers []string
	for _, other := range all {
		if other.Name == m.Name || other.SwapGroup != m.SwapGroup || other.NodeID != m.NodeID {
			continue
		}
		peers = append(peers, other.Name)
	}
	return peers
}

// List returns every model with status.
func (s *Service) List(ctx context.Context) ([]View, error) {
	list, err := s.store.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(list))
	for i, m := range list {
		names[i] = ControllerName(m.Name)
	}
	conds, err := s.store.GetConditionsForControllers(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("models: read conditions: %w", err)
	}
	eps, err := s.ListEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(list))
	for i, m := range list {
		out[i] = s.externalStatus(s.view(m, conds[ControllerName(m.Name)], swapGroupPeers(m, list)), eps)
	}
	return out, nil
}

// Get returns one model with status.
func (s *Service) Get(ctx context.Context, name string) (View, error) {
	m, err := s.store.GetModel(ctx, name)
	if err != nil {
		return View{}, err
	}
	var peers []string
	if m.SwapGroup != "" {
		group, err := s.store.ListModelsInSwapGroup(ctx, m.SwapGroup)
		if err != nil {
			return View{}, fmt.Errorf("models: list swap group: %w", err)
		}
		peers = swapGroupPeers(*m, group)
	}
	conds, err := s.store.GetConditions(ctx, ControllerName(name))
	if err != nil {
		return View{}, fmt.Errorf("models: read conditions: %w", err)
	}
	v := s.view(*m, conds, peers)
	if m.Compute == ComputeExternal {
		eps, err := s.ListEndpoints(ctx)
		if err != nil {
			return View{}, err
		}
		v = s.externalStatus(v, eps)
	}
	return v, nil
}

// externalStatus replaces the reconcile status of an external model, which
// has no controller, with its endpoint health.
func (s *Service) externalStatus(v View, eps map[string]EndpointView) View {
	if v.Model.Compute != ComputeExternal || v.Model.Deleting {
		return v
	}
	e, ok := eps[v.Model.Name]
	if !ok {
		return v
	}
	v.Ready, v.Reason, v.Message = e.Ready, e.HealthState, e.HealthError
	v.Endpoint = &e
	return v
}
