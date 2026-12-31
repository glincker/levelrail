package plugin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"strconv"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/internal/provision"
)

// ErrCreateOutcomeUnknown means a CreateServer call failed in a way that may
// still have created a billed server. It is never retried: look the server up
// by its provision id with ListServersByTag instead.
var ErrCreateOutcomeUnknown = errors.New("plugin: server create outcome unknown")

// ErrCloudEgressRefused means a cloud_provider plugin is not allowed to run
// because egress is not the strict proxy mode.
var ErrCloudEgressRefused = errors.New("plugin: cloud provider needs strict proxy egress")

// ErrCloudFlagOff means the experimental plugins feature is off, so cloud
// provider plugins neither run nor take calls.
var ErrCloudFlagOff = errors.New("plugin: cloud provider plugins need the experimental plugins feature on")

// ErrDeleteNotConfirmed means a delete was accepted but the plugin still
// reports the server. The server stays tracked as orphaned.
var ErrDeleteNotConfirmed = errors.New("plugin: server delete not confirmed gone")

// ErrCredentialSource is the only cause a CredentialError exposes, so the
// text of the secret store error never travels with it.
var ErrCredentialSource = errors.New("plugin: credential source failed")

// CredentialSource returns the provider credential for one plugin. The caller
// owns the returned slice, so it must be a fresh copy: the adapter zeroes it.
type CredentialSource func(ctx context.Context, pluginID string) ([]byte, error)

// CredentialError means the credential could not be read for a call. It never
// carries the credential or the text of the underlying error.
type CredentialError struct {
	Plugin string
	cause  error
}

func (e *CredentialError) Error() string {
	// ref: 0b03a2c41e34
	return fmt.Sprintf("plugin: no usable credential for cloud provider %q", e.Plugin)
}

// Unwrap exposes a classified cause only, never the source error text.
func (e *CredentialError) Unwrap() error { return e.cause }

// CloudCallError is a failed plugin call with the credential removed.
type CloudCallError struct {
	Op      string
	Plugin  string
	Message string
	Code    codes.Code
}

func (e *CloudCallError) Error() string {
	return fmt.Sprintf("plugin: cloud %s via %q failed: %s", e.Op, e.Plugin, e.Message)
}

// cloudAPI is the part of the generated client the adapter uses.
type cloudAPI interface {
	ValidateCredential(ctx context.Context, in *pluginpb.ValidateCredentialRequest, opts ...grpc.CallOption) (*pluginpb.ValidateCredentialResponse, error)
	ListRegions(ctx context.Context, in *pluginpb.ListCloudRegionsRequest, opts ...grpc.CallOption) (*pluginpb.ListCloudRegionsResponse, error)
	ListSizes(ctx context.Context, in *pluginpb.ListCloudSizesRequest, opts ...grpc.CallOption) (*pluginpb.ListCloudSizesResponse, error)
	CreateServer(ctx context.Context, in *pluginpb.CreateCloudServerRequest, opts ...grpc.CallOption) (*pluginpb.CreateCloudServerResponse, error)
	GetServer(ctx context.Context, in *pluginpb.GetCloudServerRequest, opts ...grpc.CallOption) (*pluginpb.GetCloudServerResponse, error)
	DeleteServer(ctx context.Context, in *pluginpb.DeleteCloudServerRequest, opts ...grpc.CallOption) (*pluginpb.DeleteCloudServerResponse, error)
	ListServersByTag(ctx context.Context, in *pluginpb.ListCloudServersByTagRequest, opts ...grpc.CallOption) (*pluginpb.ListCloudServersByTagResponse, error)
}

type cloudHolder interface{ cloudAPI() cloudAPI }

const (
	maxCloudItems  = 500
	maxCloudID     = 128
	maxCloudLabel  = 256
	maxCloudTagLen = 128
)

var cloudIDPattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._:/@-]{0,127}$`)

// CloudProvisioner adapts one enabled cloud_provider plugin to provision.Provisioner.
// It holds no credential: each call asks the source, sends it once and drops it.
type CloudProvisioner struct {
	m   *Manager
	id  string
	src CredentialSource
}

var _ provision.Provisioner = (*CloudProvisioner)(nil)

// CloudProvisioner returns the adapter for the plugin pluginID. The plugin
// package never reads the secret store itself, src does.
func (m *Manager) CloudProvisioner(pluginID string, src CredentialSource) *CloudProvisioner {
	return &CloudProvisioner{m: m, id: pluginID, src: src}
}

// ServerRef is one server found by tag.
type ServerRef struct {
	ID     string
	Name   string
	IPv4   string
	Status provision.ServerStatus
}

// ValidateCredential asks the plugin whether the stored credential works. The
// detail is plugin text, bounded and sanitised for display.
func (p *CloudProvisioner) ValidateCredential(ctx context.Context) (bool, string, error) {
	var ok bool
	var detail string
	err := p.call(ctx, "validate_credential", nil, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		r, err := c.ValidateCredential(cctx, &pluginpb.ValidateCredentialRequest{Credential: cred})
		if err != nil {
			return err
		}
		ok, detail = r.GetOk(), cc.red.clean(r.GetDetail())
		return nil
	})
	return ok, detail, err
}

// ListRegions returns the regions the plugin offers, capped and sanitised.
func (p *CloudProvisioner) ListRegions(ctx context.Context) ([]provision.Region, error) {
	var out []provision.Region
	err := p.call(ctx, "list_regions", nil, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		r, err := c.ListRegions(cctx, &pluginpb.ListCloudRegionsRequest{Credential: cred})
		if err != nil {
			return err
		}
		for _, x := range r.GetRegions() {
			if len(out) == maxCloudItems {
				break
			}
			id := x.GetId()
			if !cloudIDPattern.MatchString(id) || cc.red.leaks(id) {
				return errors.New("plugin returned a region with an invalid id")
			}
			out = append(out, provision.Region{ID: id, Name: cc.red.cleanN(x.GetName(), maxCloudLabel)})
		}
		return nil
	})
	return out, err
}

// ListSizes returns the sizes for region. Prices are the plugin's claim and are for display only.
func (p *CloudProvisioner) ListSizes(ctx context.Context, region string) ([]provision.Size, error) {
	var out []provision.Size
	err := p.call(ctx, "list_sizes", nil, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		r, err := c.ListSizes(cctx, &pluginpb.ListCloudSizesRequest{Credential: cred, Region: region})
		if err != nil {
			return err
		}
		for _, x := range r.GetSizes() {
			if len(out) == maxCloudItems {
				break
			}
			if !cloudIDPattern.MatchString(x.GetId()) || cc.red.leaks(x.GetId()) {
				return errors.New("plugin returned a size with an invalid id")
			}
			out = append(out, provision.Size{
				ID: x.GetId(), Name: cc.red.cleanN(x.GetName(), maxCloudLabel), VCPUs: clampInt(uint64(x.GetVcpu())),
				Memory: clampInt(x.GetMemoryMb()), Disk: clampInt(x.GetDiskGb()),
				PriceMonthly: displayPrice(x.GetMonthlyPrice()), Currency: cc.red.cleanN(x.GetCurrency(), 8),
			})
		}
		return nil
	})
	return out, err
}

// CreateServer is called at most once per attempt. A timeout or any unclear
// failure returns ErrCreateOutcomeUnknown because the server may exist.
func (p *CloudProvisioner) CreateServer(ctx context.Context, opts provision.CreateOpts) (string, string, error) {
	if !cloudIDPattern.MatchString(opts.ProvisionID) || len(opts.ProvisionID) > maxCloudTagLen {
		return "", "", errors.New("plugin: create needs a valid provision id")
	}
	if len(opts.UserData) > p.m.cfg.MaxEventBytes {
		return "", "", ErrTooLarge
	}
	var id, ip string
	err := p.call(ctx, "create_server", map[string]string{"provision_id": opts.ProvisionID}, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		r, err := c.CreateServer(cctx, &pluginpb.CreateCloudServerRequest{
			Credential: cred, Region: opts.Region, Size: opts.Size, Name: opts.Name, UserData: opts.UserData,
			ProvisionId: opts.ProvisionID, AllowSshInbound: opts.AllowSSHInbound, Tags: []string{opts.ProvisionID},
		})
		if err != nil {
			return err
		}
		id, ip = r.GetServerId(), r.GetIpv4()
		if cc.red.leaks(id) || cc.red.leaks(ip) {
			id, ip = "", ""
		}
		cc.serverID = id
		return nil
	})
	if err != nil {
		var ce *CloudCallError
		if errors.As(err, &ce) && !createDefinitiveFailure(ce.Code) {
			return "", "", fmt.Errorf("%w: %s", ErrCreateOutcomeUnknown, ce.Message)
		}
		return "", "", err
	}
	// A reply with a bad id leaves a server we cannot name, so it is unknown too.
	if !cloudIDPattern.MatchString(id) {
		return "", "", fmt.Errorf("%w: plugin returned no usable server id", ErrCreateOutcomeUnknown)
	}
	addr, err := cleanIPv4(ip)
	if err != nil {
		return id, "", nil //nolint:nilerr // the server exists, GetServer reports its address later
	}
	return id, addr, nil
}

// createDefinitiveFailure lists the codes where the plugin refused before
// acting. FailedPrecondition is left out: it can follow a partial create.
// Billing safety rests on trusting the plugin inside its token scope.
func createDefinitiveFailure(c codes.Code) bool {
	switch c {
	case codes.InvalidArgument, codes.Unauthenticated, codes.PermissionDenied:
		return true
	}
	return false
}

// GetServer reports a normalized state. A server the plugin says is gone is
// provision.ErrInstanceNotFound, and an unknown state is an error.
func (p *CloudProvisioner) GetServer(ctx context.Context, id string) (provision.ServerStatus, string, error) {
	if !cloudIDPattern.MatchString(id) {
		return "", "", errors.New("plugin: invalid server id")
	}
	var st pluginpb.CloudServerState
	var ip string
	err := p.call(ctx, "get_server", map[string]string{"server_id": id}, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		r, err := c.GetServer(cctx, &pluginpb.GetCloudServerRequest{Credential: cred, ServerId: id})
		if err != nil {
			return err
		}
		st, ip = r.GetState(), r.GetIpv4()
		if cc.red.leaks(ip) {
			ip = ""
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	state, err := mapCloudState(st)
	if err != nil {
		return "", "", err
	}
	if state == "" {
		return "", "", fmt.Errorf("plugin: %w", provision.ErrInstanceNotFound)
	}
	addr, err := cleanIPv4(ip)
	if err != nil {
		return "", "", err
	}
	return state, addr, nil
}

// DeleteServer treats a server that is already gone as success.
func (p *CloudProvisioner) DeleteServer(ctx context.Context, id string) error {
	if !cloudIDPattern.MatchString(id) {
		return errors.New("plugin: invalid server id")
	}
	err := p.call(ctx, "delete_server", map[string]string{"server_id": id}, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		cc.serverID = id
		_, err := c.DeleteServer(cctx, &pluginpb.DeleteCloudServerRequest{Credential: cred, ServerId: id})
		if status.Code(err) == codes.NotFound {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	// A plugin that claims success is not taken at its word: the server must read as gone.
	_, _, gerr := p.GetServer(ctx, id)
	if errors.Is(gerr, provision.ErrInstanceNotFound) {
		return nil
	}
	var ce *CloudCallError
	if errors.As(gerr, &ce) && ce.Code == codes.NotFound {
		return nil
	}
	if gerr != nil {
		return fmt.Errorf("%w: %w", ErrDeleteNotConfirmed, gerr)
	}
	return ErrDeleteNotConfirmed
}

// ListServersByTag finds servers carrying tag, used to resolve an unknown create outcome.
func (p *CloudProvisioner) ListServersByTag(ctx context.Context, tag string) ([]ServerRef, error) {
	if !cloudIDPattern.MatchString(tag) || len(tag) > maxCloudTagLen {
		return nil, errors.New("plugin: invalid tag")
	}
	var out []ServerRef
	err := p.call(ctx, "list_servers_by_tag", map[string]string{"provision_id": tag}, func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error {
		r, err := c.ListServersByTag(cctx, &pluginpb.ListCloudServersByTagRequest{Credential: cred, Tag: tag})
		if err != nil {
			return err
		}
		for _, x := range r.GetServers() {
			if len(out) == maxCloudItems {
				break
			}
			st, err := mapCloudState(x.GetState())
			if err != nil {
				return err
			}
			if st == "" {
				continue
			}
			if !cloudIDPattern.MatchString(x.GetServerId()) || cc.red.leaks(x.GetServerId()) {
				return errors.New("plugin returned a server with an invalid id")
			}
			ip := ""
			if !cc.red.leaks(x.GetIpv4()) {
				ip, _ = cleanIPv4(x.GetIpv4())
			}
			out = append(out, ServerRef{ID: x.GetServerId(), Name: cc.red.cleanN(x.GetName(), maxCloudLabel), IPv4: ip, Status: st})
		}
		return nil
	})
	return out, err
}

// cloudCall carries per call state from the adapter to each operation.
type cloudCall struct {
	red      *cloudRedactor
	serverID string
}

// call runs one plugin call. The credential is read here, handed to fn for
// this call only, and zeroed afterwards. It reaches no log, audit row or error.
func (p *CloudProvisioner) call(ctx context.Context, op string, audit map[string]string, fn func(cctx context.Context, c cloudAPI, cred []byte, cc *cloudCall) error) error {
	m := p.m
	if !experimental.Enabled(experimental.Plugins) {
		return ErrCloudFlagOff
	}
	rec, err := m.store.GetPlugin(ctx, p.id)
	if err != nil {
		return err
	}
	if rec.Kind != KindCloudProvider {
		return fmt.Errorf("plugin: %q is not a %s", p.id, KindCloudProvider)
	}
	if rec.State != StateEnabled {
		return fmt.Errorf("%w: plugin is %s", ErrUnavailable, rec.State)
	}
	if !m.proxyMode() {
		return ErrCloudEgressRefused
	}
	in := m.inst(p.id)
	client, err := m.admit(in)
	if err != nil {
		return err
	}
	defer func() { <-in.sem }()
	// The live setting alone says nothing about how this container was started.
	in.mu.Lock()
	started := in.egressMode
	in.mu.Unlock()
	if started != EgressProxy {
		return ErrCloudEgressRefused
	}
	holder, ok := client.(cloudHolder)
	if !ok {
		return ErrUnavailable
	}

	detail := map[string]string{"call": op, "version": rec.Version, "digest": rec.Digest}
	for k, v := range audit {
		detail[k] = truncateUTF8(v, maxCloudTagLen)
	}
	if err := m.audit.Record(ctx, AuditEvent{Action: AuditAbilityUsed, Actor: "plugin:" + p.id, Plugin: p.id, Detail: detail}); err != nil {
		return fmt.Errorf("plugin: audit failed, call refused: %w", err)
	}

	raw, err := p.src(ctx, p.id)
	defer clear(raw)
	if err != nil {
		return &CredentialError{Plugin: p.id, cause: classifyCredentialErr(err)}
	}
	if len(raw) == 0 {
		return &CredentialError{Plugin: p.id}
	}
	if len(raw) > m.cfg.MaxSecretBytes {
		return ErrTooLarge
	}
	// The request owns its own copy: after a timeout the transport may still read it.
	cred := slices.Clone(raw)
	cctx, cancel := context.WithTimeout(ctx, m.cfg.ProvisionTimeout)
	defer cancel()
	cc := &cloudCall{red: newCloudRedactor(raw, m.cfg.MaxResponseBytes)}
	in.noteCredentialSent()
	ferr := fn(cctx, holder.cloudAPI(), cred, cc)
	code := codes.OK
	if ferr != nil {
		code = callCode(ferr)
	}
	// A timed out or cancelled call may leave the transport still reading the
	// request, so only a settled failure or success lets the copy be zeroed.
	if code != codes.DeadlineExceeded && code != codes.Canceled {
		clear(cred)
	}
	m.recordCloudOutcome(ctx, p.id, op, rec, cc.serverID, code)
	if ferr != nil {
		m.noteCallResult(in, false)
		return &CloudCallError{Op: op, Plugin: p.id, Code: code, Message: cc.red.clean(ferr.Error())}
	}
	m.noteCallResult(in, true)
	return nil
}

// recordCloudOutcome writes the result row. It never carries the credential,
// and a failed write cannot undo a call that already happened.
func (m *Manager) recordCloudOutcome(ctx context.Context, id, op string, rec Record, serverID string, code codes.Code) {
	class := "ok"
	switch code {
	case codes.OK:
	case codes.DeadlineExceeded:
		class = "timeout"
	case codes.Canceled:
		class = "canceled"
	default:
		class = "error"
	}
	d := map[string]string{"call": op, "phase": "result", "outcome": class, "code": code.String(), "version": rec.Version, "digest": rec.Digest}
	if serverID != "" {
		d["server_id"] = truncateUTF8(serverID, maxCloudID)
	}
	if err := m.audit.Record(context.WithoutCancel(ctx), AuditEvent{Action: AuditAbilityUsed, Actor: "plugin:" + id, Plugin: id, Detail: d}); err != nil {
		m.log.Warn("plugin cloud result audit failed", "plugin", id, "call", op)
	}
}

// classifyCredentialErr keeps a timeout or cancel visible and turns any other
// source error into one sentinel, so its text never travels with the error.
func classifyCredentialErr(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return context.Canceled
	}
	return ErrCredentialSource
}

// callCode maps timeouts and cancellations to gRPC codes so callers branch on one type.
func callCode(err error) codes.Code {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return codes.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return codes.Canceled
	}
	if s, ok := status.FromError(err); ok {
		return s.Code()
	}
	return codes.Unknown
}

func mapCloudState(s pluginpb.CloudServerState) (provision.ServerStatus, error) {
	switch s {
	case pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING:
		return provision.ServerStatusPending, nil
	case pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING:
		return provision.ServerStatusRunning, nil
	case pluginpb.CloudServerState_CLOUD_SERVER_STATE_ERROR:
		return provision.ServerStatusError, nil
	case pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE:
		return "", nil
	}
	return "", errors.New("plugin: unknown server state")
}

func cleanIPv4(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	ip := net.ParseIP(s)
	if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return "", errors.New("plugin: invalid server address")
	}
	return ip.To4().String(), nil
}

func clampInt(v uint64) int {
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	return int(v)
}

// displayPrice formats a plugin-claimed price. It is never used for a decision.
func displayPrice(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return ""
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}
