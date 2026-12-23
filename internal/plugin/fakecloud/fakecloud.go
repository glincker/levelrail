// Package fakecloud is an in memory cloud and the cloud_provider plugin service
// in front of it. It exists so the host's create, unknown outcome and spend
// paths run with no account and no network. It never logs or echoes a credential.
package fakecloud

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	// ContractVersion is the cloud_provider contract this plugin speaks.
	ContractVersion = 1
	// Name is the plugin and provider id.
	Name = "fakecloud"
	// Version is the plugin release.
	Version = "0.1.0"

	hoursPerMonth = 730
)

// Credentials that switch fault modes. Any other non empty credential works.
const (
	FaultTimeout          = "fault:timeout"
	Fault500              = "fault:500"
	FaultCreatedThenError = "fault:created-then-error"
	FaultBadCredential    = "fault:bad-credential" //nolint:gosec // a test switch word, not a secret
	// FaultLeakDetail makes readiness details echo the credential, to prove the host redacts them.
	FaultLeakDetail = "fault:leak-detail"
)

// Config tunes timing. Zero values mean no delay.
type Config struct {
	// CreateDelay is how long CreateServer takes before it answers.
	CreateDelay time.Duration
	// ReadyAfter is how long a server reports pending after it is created.
	ReadyAfter time.Duration
	// Readiness seeds the account checks. Empty uses DefaultReadiness.
	Readiness []Check
}

// Check is one seeded account readiness check.
type Check struct {
	ID, Label, Detail, ManualURL string
	State                        pluginpb.ReadinessState
	Fix                          pluginpb.ReadinessFix
}

// DefaultReadiness is the seed when Config.Readiness is empty.
func DefaultReadiness() []Check {
	return []Check{
		{ID: "credential_valid", Label: "Credential works", State: pluginpb.ReadinessState_READINESS_STATE_OK, Fix: pluginpb.ReadinessFix_READINESS_FIX_NONE},
		{ID: "network", Label: "Network exists", Detail: "No network tagged for Levelrail", State: pluginpb.ReadinessState_READINESS_STATE_MISSING, Fix: pluginpb.ReadinessFix_READINESS_FIX_PREPARE},
		{ID: "quota", Label: "Server quota", State: pluginpb.ReadinessState_READINESS_STATE_UNKNOWN, Fix: pluginpb.ReadinessFix_READINESS_FIX_NONE},
	}
}

type size struct {
	id, name       string
	vcpu           uint32
	memMB, diskGB  uint64
	hourlyMicroUSD int64
}

var sizes = []size{
	{"fc-small", "Small", 1, 1024, 25, 6000},
	{"fc-medium", "Medium", 2, 4096, 50, 20000},
	{"fc-large", "Large", 4, 8192, 100, 55000},
}

var regions = []*pluginpb.CloudRegion{{Id: "fc-east-1", Name: "East"}, {Id: "fc-west-1", Name: "West"}}

var images = []*pluginpb.CloudImage{{Id: "ubuntu-24-04", Name: "Ubuntu 24.04 LTS"}, {Id: "debian-12", Name: "Debian 12"}}

type server struct {
	id, name, ip string
	tags         []string
	created      time.Time
	deleted      bool
}

// Service is the fake cloud and its CloudProviderService.
type Service struct {
	pluginpb.UnimplementedCloudProviderServiceServer
	cfg Config
	now func() time.Time

	mu      sync.Mutex
	servers map[string]*server
	byTag   map[string]string
	next    int
	creates int

	checks   []Check
	prepares int
	made     int
}

// New returns an empty fake cloud.
func New(cfg Config) *Service {
	// ref: f3c6173ebefa
	checks := cfg.Readiness
	if len(checks) == 0 {
		checks = DefaultReadiness()
	}
	return &Service{cfg: cfg, now: time.Now, servers: map[string]*server{}, byTag: map[string]string{}, checks: slices.Clone(checks)}
}

// CreateCalls is how many CreateServer requests reached the plugin, valid or not.
func (s *Service) CreateCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates
}

// LiveServers is how many servers exist and are not deleted.
func (s *Service) LiveServers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, v := range s.servers {
		if !v.deleted {
			n++
		}
	}
	return n
}

// token reads the credential: a plain string, or a JSON object with a token field.
func token(raw []byte) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if t, ok := obj["token"].(string); ok {
			return t
		}
	}
	return strings.TrimSpace(string(raw))
}

func authErr() error { return status.Error(codes.Unauthenticated, "credential rejected") }

// auth rejects an empty credential and the bad credential fault.
func auth(raw []byte) (string, error) {
	t := token(raw)
	if t == "" || t == FaultBadCredential {
		return "", authErr()
	}
	return t, nil
}

// DescribeProvider reports the provider card.
func (s *Service) DescribeProvider(context.Context, *pluginpb.DescribeProviderRequest) (*pluginpb.DescribeProviderResponse, error) {
	return &pluginpb.DescribeProviderResponse{
		Id: Name, DisplayName: "Fake Cloud", LogoSlug: "server",
		CredentialFields: []*pluginpb.CloudCredentialField{{Name: "token", Label: "API token", Secret: true, Required: true}},
		SupportsTags:     true, ContractVersion: ContractVersion,
	}, nil
}

// ValidateCredential accepts any credential except the bad credential fault.
func (s *Service) ValidateCredential(_ context.Context, in *pluginpb.ValidateCredentialRequest) (*pluginpb.ValidateCredentialResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return &pluginpb.ValidateCredentialResponse{Ok: false, Detail: "credential rejected"}, nil
	}
	return &pluginpb.ValidateCredentialResponse{Ok: true, Detail: "credential accepted"}, nil
}

// ListRegions returns two fixed regions.
func (s *Service) ListRegions(_ context.Context, in *pluginpb.ListCloudRegionsRequest) (*pluginpb.ListCloudRegionsResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return nil, err
	}
	return &pluginpb.ListCloudRegionsResponse{Regions: regions}, nil
}

// ListSizes returns three sizes. The monthly price is the hourly micros price
// times 730 hours, so it is an exact whole number of micros.
func (s *Service) ListSizes(_ context.Context, in *pluginpb.ListCloudSizesRequest) (*pluginpb.ListCloudSizesResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return nil, err
	}
	if !knownRegion(in.GetRegion()) {
		return nil, status.Error(codes.InvalidArgument, "unknown region")
	}
	out := make([]*pluginpb.CloudSize, 0, len(sizes))
	for _, z := range sizes {
		out = append(out, &pluginpb.CloudSize{
			Id: z.id, Name: z.name, Vcpu: z.vcpu, MemoryMb: z.memMB, DiskGb: z.diskGB,
			MonthlyPrice: float64(z.hourlyMicroUSD*hoursPerMonth) / 1e6, Currency: "USD",
		})
	}
	return &pluginpb.ListCloudSizesResponse{Sizes: out}, nil
}

// ListImages returns two images.
func (s *Service) ListImages(_ context.Context, in *pluginpb.ListCloudImagesRequest) (*pluginpb.ListCloudImagesResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return nil, err
	}
	return &pluginpb.ListCloudImagesResponse{Images: images}, nil
}

func knownRegion(id string) bool {
	for _, r := range regions {
		if r.GetId() == id {
			return true
		}
	}
	return false
}

func knownSize(id string) bool {
	for _, z := range sizes {
		if z.id == id {
			return true
		}
	}
	return false
}

// CreateServer is idempotent by provision id: a second call returns the same server.
func (s *Service) CreateServer(ctx context.Context, in *pluginpb.CreateCloudServerRequest) (*pluginpb.CreateCloudServerResponse, error) {
	s.mu.Lock()
	s.creates++
	s.mu.Unlock()
	tok, err := auth(in.GetCredential())
	if err != nil {
		return nil, err
	}
	if in.GetProvisionId() == "" || !knownRegion(in.GetRegion()) || !knownSize(in.GetSize()) {
		return nil, status.Error(codes.InvalidArgument, "provision id, a known region and a known size are required")
	}
	if tok == FaultTimeout {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if s.cfg.CreateDelay > 0 {
		select {
		case <-time.After(s.cfg.CreateDelay):
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		}
	}
	if tok == Fault500 {
		return nil, status.Error(codes.Internal, "fake cloud internal error")
	}
	srv := s.add(in)
	if tok == FaultCreatedThenError {
		return nil, status.Error(codes.Internal, "fake cloud error after the server was created")
	}
	return &pluginpb.CreateCloudServerResponse{ServerId: srv.id, Ipv4: srv.ip}, nil
}

func (s *Service) add(in *pluginpb.CreateCloudServerRequest) server {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.byTag[in.GetProvisionId()]; ok && !s.servers[id].deleted {
		return *s.servers[id]
	}
	s.next++
	id := fmt.Sprintf("fc-srv-%d", s.next)
	name := in.GetName()
	if name == "" {
		name = id
	}
	srv := &server{id: id, name: name, ip: fmt.Sprintf("203.0.113.%d", s.next%250+1), tags: append([]string{in.GetProvisionId()}, in.GetTags()...), created: s.now()}
	s.servers[id] = srv
	s.byTag[in.GetProvisionId()] = id
	return *srv
}

func (s *Service) state(v *server) pluginpb.CloudServerState {
	switch {
	case v == nil || v.deleted:
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE
	case s.now().Sub(v.created) < s.cfg.ReadyAfter:
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING
	}
	return pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING
}

// GetServer reports pending, running or gone. An unknown id reads as gone.
func (s *Service) GetServer(_ context.Context, in *pluginpb.GetCloudServerRequest) (*pluginpb.GetCloudServerResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.servers[in.GetServerId()]
	resp := &pluginpb.GetCloudServerResponse{State: s.state(v)}
	if v != nil && !v.deleted {
		resp.Ipv4 = v.ip
	}
	return resp, nil
}

// DeleteServer treats a server that is already gone, or never existed, as success.
func (s *Service) DeleteServer(_ context.Context, in *pluginpb.DeleteCloudServerRequest) (*pluginpb.DeleteCloudServerResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v := s.servers[in.GetServerId()]; v != nil {
		v.deleted = true
	}
	return &pluginpb.DeleteCloudServerResponse{}, nil
}

// ListServersByTag finds live servers carrying tag.
func (s *Service) ListServersByTag(_ context.Context, in *pluginpb.ListCloudServersByTagRequest) (*pluginpb.ListCloudServersByTagResponse, error) {
	if _, err := auth(in.GetCredential()); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*pluginpb.CloudServerRef
	for _, v := range s.servers {
		if v.deleted {
			continue
		}
		for _, t := range v.tags {
			if t == in.GetTag() {
				out = append(out, &pluginpb.CloudServerRef{ServerId: v.id, Name: v.name, Ipv4: v.ip, State: s.state(v)})
				break
			}
		}
	}
	return &pluginpb.ListCloudServersByTagResponse{Servers: out}, nil
}

// EnsureFirewall is not offered: DescribeProvider reports no firewall support.
func (s *Service) EnsureFirewall(context.Context, *pluginpb.EnsureCloudFirewallRequest) (*pluginpb.EnsureCloudFirewallResponse, error) {
	return nil, status.Error(codes.Unimplemented, "firewall is not supported")
}

// Plugin serves the shared PluginService half of the contract.
type Plugin struct {
	pluginpb.UnimplementedPluginServiceServer
}

// Describe reports the kind and contract version.
func (Plugin) Describe(_ context.Context, req *pluginpb.DescribeRequest) (*pluginpb.DescribeResponse, error) {
	for _, v := range req.GetHostContractVersions() {
		if v == ContractVersion {
			return &pluginpb.DescribeResponse{
				ContractVersion: ContractVersion, Name: Name, Version: Version, Kind: "cloud_provider",
				RequestedAbilities: []string{"read"}, ConfigSchema: `{"type":"object","additionalProperties":false}`,
			}, nil
		}
	}
	return nil, status.Error(codes.FailedPrecondition, "no common contract version")
}

// Health always reports ok.
func (Plugin) Health(context.Context, *pluginpb.HealthRequest) (*pluginpb.HealthResponse, error) {
	return &pluginpb.HealthResponse{Ok: true}, nil
}

// PrepareCalls is how many PrepareAccount requests reached the plugin.
func (s *Service) PrepareCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prepares
}

// ResourcesMade is how many resources prepare created in total.
func (s *Service) ResourcesMade() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.made
}

// DescribeReadiness reports the seeded checks with their current state.
func (s *Service) DescribeReadiness(_ context.Context, in *pluginpb.DescribeReadinessRequest) (*pluginpb.DescribeReadinessResponse, error) {
	tok := token(in.GetCredential())
	if tok == FaultBadCredential {
		return nil, status.Error(codes.Unauthenticated, "the credential was refused")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*pluginpb.ReadinessCheck, 0, len(s.checks))
	for _, c := range s.checks {
		detail := c.Detail
		if tok == FaultLeakDetail {
			detail = "key " + tok
		}
		out = append(out, &pluginpb.ReadinessCheck{Id: c.ID, Label: c.Label, State: c.State, Detail: detail, Fix: c.Fix, ManualUrl: c.ManualURL})
	}
	return &pluginpb.DescribeReadinessResponse{Checks: out}, nil
}

// PrepareAccount fixes the requested missing checks once. A check already ok creates nothing.
func (s *Service) PrepareAccount(_ context.Context, in *pluginpb.PrepareAccountRequest) (*pluginpb.PrepareAccountResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prepares++
	idx := func(id string) int { return slices.IndexFunc(s.checks, func(c Check) bool { return c.ID == id }) }
	for _, id := range in.GetCheckIds() {
		if idx(id) < 0 {
			return nil, status.Error(codes.InvalidArgument, "unknown check id")
		}
	}
	var out []*pluginpb.PrepareCheckResult
	for _, id := range in.GetCheckIds() {
		c := &s.checks[idx(id)]
		res := &pluginpb.PrepareCheckResult{CheckId: id, State: c.State}
		switch {
		case c.State == pluginpb.ReadinessState_READINESS_STATE_OK:
			res.Detail = "already in place"
		case c.State == pluginpb.ReadinessState_READINESS_STATE_MISSING && c.Fix == pluginpb.ReadinessFix_READINESS_FIX_PREPARE:
			s.made++
			c.State = pluginpb.ReadinessState_READINESS_STATE_OK
			res.State = c.State
			res.CreatedIds = []string{fmt.Sprintf("fc-%s-%d", id, s.made)}
		default:
			res.Detail = "this check cannot be prepared"
		}
		out = append(out, res)
	}
	return &pluginpb.PrepareAccountResponse{Results: out}, nil
}
