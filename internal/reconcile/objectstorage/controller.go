// Package objectstorage converges the built-in object storage gateway and the
// buckets and per-bucket accounts inside it.
package objectstorage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// ControllerName is the reconcile_status name the API reads gateway status from.
const ControllerName = "object-storage"

// DefaultImage is the gateway image, pinned by digest.
const DefaultImage = "versity/versitygw@sha256:6c597c8e9f7aa4ea25ebc1c414349949d1b385a08eac84705e1ec2a876bb8158"

// Defaults for the boot configurable settings.
const (
	DefaultHostPort    = 5560
	DefaultMemoryBytes = 256 << 20
)

// RootSecretsService is the secrets namespace of the gateway's root credential.
const RootSecretsService = "object-storage/root"

// Secret keys of every account, the same names storage destinations use.
const (
	AccessKeyEnvKey = "access_key_id"
	SecretKeyEnvKey = "secret_access_key" //nolint:gosec // secret key name, not a credential
)

const (
	containerPort = 7070
	healthPath    = "/health"
	dataPath      = "/data"
	iamPath       = "/iam"
	loopbackIP    = "127.0.0.1"
	configLabel   = "objects.config"
	stopTimeout   = 30 * time.Second
	retryAfter    = 5 * time.Second
	disabledText  = "object storage is turned off"
	notEmptyText  = "not deleted: the bucket still has objects, delete with purge to remove them"
)

// Store is the database surface the controller needs.
type Store interface {
	GetObjectStorageSettings(ctx context.Context) (store.ObjectStorageSettings, error)
	ListStorageBuckets(ctx context.Context) ([]store.StorageBucket, error)
	ListStorageBucketBindings(ctx context.Context, appName string) ([]store.StorageBucketBinding, error)
	SetStorageBucketStateIf(ctx context.Context, observed store.StorageBucket, state, reason string) error
	CancelStorageBucketDelete(ctx context.Context, id, reason string) error
	SetBackupTargetEndpoint(ctx context.Context, id, endpoint string) error
	DeleteBuiltinBucket(ctx context.Context, id string) error
	GetDashboardURL(ctx context.Context) (string, error)
}

// Secrets is the secrets surface the controller needs.
type Secrets interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
}

// Controller converges the gateway container and its buckets.
type Controller struct {
	store   Store
	secrets Secrets
	runtime docker.Runtime

	prefix     string
	image      string
	hostPort   int
	memory     int64
	gateway    Gateway
	appNetwork func(ctx context.Context, appName string) (string, error)
}

// Option configures a Controller.
type Option func(*Controller)

// WithContainerPrefix sets the prefix of container and volume names.
func WithContainerPrefix(prefix string) Option { return func(c *Controller) { c.prefix = prefix } }

// WithImage overrides the gateway image.
func WithImage(image string) Option {
	// ref: 2ef46b9ff24c
	return func(c *Controller) {
		if image != "" {
			c.image = image
		}
	}
}

// WithHostPort overrides the loopback port.
func WithHostPort(port int) Option {
	return func(c *Controller) {
		if port > 0 {
			c.hostPort = port
		}
	}
}

// WithMemoryLimit overrides the container memory limit.
func WithMemoryLimit(bytes int64) Option {
	return func(c *Controller) {
		if bytes > 0 {
			c.memory = bytes
		}
	}
}

// WithAppNetwork sets how a bound app's private network is named.
func WithAppNetwork(f func(ctx context.Context, appName string) (string, error)) Option {
	return func(c *Controller) { c.appNetwork = f }
}

// WithGateway replaces the HTTP gateway client, for tests.
func WithGateway(g Gateway) Option { return func(c *Controller) { c.gateway = g } }

// New builds a Controller. secrets may be nil when no master key is configured.
func New(st Store, sec Secrets, runtime docker.Runtime, opts ...Option) *Controller {
	c := &Controller{store: st, secrets: sec, runtime: runtime, image: DefaultImage, hostPort: DefaultHostPort, memory: DefaultMemoryBytes}
	for _, opt := range opts {
		opt(c)
	}
	if c.gateway == nil {
		c.gateway = httpGateway{endpoint: c.endpoint(), client: objectstore.NewLoopbackClient()}
	}
	return c
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return ControllerName }

// ContainerName is the gateway container and its DNS name on app networks.
func ContainerName(prefix string) string {
	if prefix == "" {
		prefix = "platform"
	}
	return prefix + "-objects"
}

// InternalEndpoint is the address a bound app uses on its private network.
func InternalEndpoint(prefix string) string {
	return fmt.Sprintf("http://%s:%d", ContainerName(prefix), containerPort)
}

func (c *Controller) endpoint() string { return fmt.Sprintf("http://%s:%d", loopbackIP, c.hostPort) }

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	settings, err := c.store.GetObjectStorageSettings(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("objectstorage: %w", err)
	}
	all, err := c.store.ListStorageBuckets(ctx)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("objectstorage: %w", err)
	}
	buckets := slices.DeleteFunc(all, func(b store.StorageBucket) bool { return b.BackendBucket == "" })

	name := ContainerName(c.prefix)
	state, err := c.runtime.InspectByName(ctx, name)
	if err != nil {
		return notReady("InspectFailed", err), fmt.Errorf("objectstorage: inspect %q: %w", name, err)
	}
	if !settings.Enabled {
		return c.disable(ctx, state, buckets)
	}
	if c.secrets == nil {
		return notReady("SecretsNotConfigured", errors.New("object storage needs a secrets master key")), nil
	}

	root, err := c.ensureKeyPair(ctx, RootSecretsService)
	if err != nil {
		return notReady("CredentialFailed", err), fmt.Errorf("objectstorage: root credential: %w", err)
	}
	state, err = c.ensureContainer(ctx, state, root)
	if err != nil {
		return notReady("ContainerFailed", err), fmt.Errorf("objectstorage: %w", err)
	}
	if err := c.gateway.Healthy(ctx); err != nil {
		res := notReady("GatewayUnavailable", err)
		res.RequeueAfter, res.KeyOnly = retryAfter, true
		return res, nil
	}

	admin := c.gateway.Admin(root)
	seen, err := observe(ctx, admin)
	if err != nil {
		return notReady("GatewayUnavailable", err), fmt.Errorf("objectstorage: %w", err)
	}
	origin := c.dashboardOrigin(ctx)

	var errs []error
	for _, b := range buckets {
		if b.State == store.BucketStateDeleting {
			if err := c.deleteBucket(ctx, admin, root, seen, b); err != nil {
				errs = append(errs, fmt.Errorf("delete bucket %s: %w", b.ID, err))
			}
			continue
		}
		next, reason := store.BucketStateReady, ""
		if err := c.ensureBucket(ctx, admin, seen, origin, b); err != nil {
			errs = append(errs, fmt.Errorf("bucket %s: %w", b.ID, err))
			next, reason = store.BucketStateFailed, err.Error()
		}
		// A ready bucket keeps its reason, so a refused delete stays visible.
		if b.State != next || (next == store.BucketStateFailed && b.StateReason != reason) {
			if err := c.store.SetStorageBucketStateIf(ctx, b, next, reason); err != nil {
				errs = append(errs, err)
			}
		}
	}
	waiting, err := c.syncNetworks(ctx, state, buckets)
	if err != nil {
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return notReady("BucketsFailed", err), fmt.Errorf("objectstorage: %w", err)
	}
	res := ready("Running")
	if waiting {
		res.RequeueAfter, res.KeyOnly = retryAfter, true
	}
	return res, nil
}

type observed struct {
	accounts map[string]bool
	owners   map[string]string
}

func observe(ctx context.Context, admin AdminAPI) (observed, error) {
	o := observed{accounts: map[string]bool{}, owners: map[string]string{}}
	accounts, err := admin.ListAccounts(ctx)
	if err != nil {
		return o, fmt.Errorf("list accounts: %w", err)
	}
	for _, a := range accounts {
		o.accounts[a] = true
	}
	buckets, err := admin.ListBuckets(ctx)
	if err != nil {
		return o, fmt.Errorf("list buckets: %w", err)
	}
	for _, b := range buckets {
		o.owners[b.Name] = b.Owner
	}
	return o, nil
}

// ensureKeyPair returns the stored pair, generating one when either half is missing.
func (c *Controller) ensureKeyPair(ctx context.Context, service string) (objectstore.Account, error) {
	var acc objectstore.Account
	complete := true
	for _, key := range []string{AccessKeyEnvKey, SecretKeyEnvKey} {
		ok, err := c.secrets.Exists(ctx, service, key)
		if err != nil {
			return acc, fmt.Errorf("check %s: %w", key, err)
		}
		complete = complete && ok
	}
	if !complete {
		access, secret, err := objectstore.NewKeyPair()
		if err != nil {
			return acc, err
		}
		// Access id last: a half write is detected and regenerated.
		if err := c.secrets.SetValue(ctx, service, SecretKeyEnvKey, secret); err != nil {
			return acc, fmt.Errorf("save secret key: %w", err)
		}
		if err := c.secrets.SetValue(ctx, service, AccessKeyEnvKey, access); err != nil {
			return acc, fmt.Errorf("save access key: %w", err)
		}
		return objectstore.Account{Access: access, Secret: secret}, nil
	}
	var err error
	if acc.Access, err = c.secrets.Resolve(ctx, service, AccessKeyEnvKey); err != nil {
		return acc, fmt.Errorf("resolve access key: %w", err)
	}
	if acc.Secret, err = c.secrets.Resolve(ctx, service, SecretKeyEnvKey); err != nil {
		return acc, fmt.Errorf("resolve secret key: %w", err)
	}
	return acc, nil
}

func (c *Controller) ensureContainer(ctx context.Context, state *docker.ContainerState, root objectstore.Account) (*docker.ContainerState, error) {
	name := ContainerName(c.prefix)
	vols := []docker.VolumeMount{{Name: name + "-data", ContainerPath: dataPath}, {Name: name + "-iam", ContainerPath: iamPath}}
	for _, v := range vols {
		if err := docker.EnsureVolumeFor(ctx, c.runtime, v.Name, docker.VolumeOwner{App: "object-storage", Name: v.Name}); err != nil {
			return nil, fmt.Errorf("ensure volume %q: %w", v.Name, err)
		}
	}
	config := fmt.Sprintf("%d/%d", c.hostPort, c.memory)
	spec := docker.ContainerSpec{
		Name:  name,
		Image: c.image,
		Env: map[string]string{ //nolint:gosec // generated root credential, read from the secrets store
			"VGW_BACKEND":     "posix",
			"VGW_BACKEND_ARG": dataPath,
			"VGW_PORT":        fmt.Sprintf(":%d", containerPort),
			"VGW_IAM_DIR":     iamPath,
			"VGW_HEALTH":      healthPath,
			"VGW_REGION":      objectstore.BuiltinRegion,
			"ROOT_ACCESS_KEY": root.Access,
			"ROOT_SECRET_KEY": root.Secret,
		},
		Volumes:       vols,
		Ports:         []docker.PortBinding{{ContainerPort: containerPort, HostPort: c.hostPort, HostIP: loopbackIP}},
		RestartPolicy: "unless-stopped",
		Labels:        map[string]string{configLabel: config},
		Resources:     &docker.Resources{MemoryBytes: c.memory},
	}

	exposed := state != nil && slices.ContainsFunc(state.Ports, func(p docker.PortBinding) bool {
		return p.HostPort == c.hostPort && p.HostIP != loopbackIP
	})
	switch {
	case state == nil:
	case exposed || !docker.SameImageRef(state.Image, c.image) || (!state.LabelsUnknown && state.Labels[configLabel] != config):
		if err := c.remove(ctx, state); err != nil {
			return nil, err
		}
	case !state.Running:
		if err := c.runtime.Start(ctx, state.ID); err != nil {
			return nil, fmt.Errorf("start %q: %w", name, err)
		}
		return state, nil
	default:
		return state, nil
	}
	id, err := c.runtime.Create(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("create %q: %w", name, err)
	}
	if err := c.runtime.Start(ctx, id); err != nil {
		return nil, fmt.Errorf("start %q: %w", name, err)
	}
	return c.runtime.InspectByName(ctx, name)
}

func (c *Controller) remove(ctx context.Context, state *docker.ContainerState) error {
	if state.Running {
		if err := c.runtime.Stop(ctx, state.ID, stopTimeout); err != nil {
			return fmt.Errorf("stop %q: %w", state.Name, err)
		}
	}
	if err := c.runtime.Remove(ctx, state.ID, true); err != nil {
		return fmt.Errorf("remove %q: %w", state.Name, err)
	}
	return nil
}

// disable removes the container and keeps the volumes, so turning it back on loses nothing.
func (c *Controller) disable(ctx context.Context, state *docker.ContainerState, buckets []store.StorageBucket) (reconcile.Result, error) {
	if state != nil {
		if err := c.remove(ctx, state); err != nil {
			return notReady("RemoveFailed", err), fmt.Errorf("objectstorage: %w", err)
		}
	}
	for _, b := range buckets {
		if b.State == store.BucketStateDeleting || b.StateReason == disabledText {
			continue
		}
		if err := c.store.SetStorageBucketStateIf(ctx, b, store.BucketStateFailed, disabledText); err != nil {
			return notReady("StoreError", err), fmt.Errorf("objectstorage: %w", err)
		}
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: "Disabled",
	}}}, nil
}

func (c *Controller) ensureBucket(ctx context.Context, admin AdminAPI, seen observed, origin string, b store.StorageBucket) error {
	acc, err := c.ensureKeyPair(ctx, store.BackupTargetSecretsKey(b.TargetID))
	if err != nil {
		return fmt.Errorf("credential: %w", err)
	}
	// The secret is set every pass, so a rotation is never missed.
	switch {
	case !seen.accounts[acc.Access]:
		if err := admin.CreateAccount(ctx, acc); err != nil {
			return fmt.Errorf("create account: %w", err)
		}
	default:
		if err := admin.SetAccountSecret(ctx, acc); err != nil {
			return fmt.Errorf("update account: %w", err)
		}
	}
	owner, exists := seen.owners[b.BackendBucket]
	switch {
	case !exists:
		if err := admin.CreateBucket(ctx, b.BackendBucket, acc.Access); err != nil {
			return fmt.Errorf("create bucket: %w", err)
		}
	case owner != acc.Access:
		if err := admin.SetBucketOwner(ctx, b.BackendBucket, acc.Access); err != nil {
			return fmt.Errorf("set bucket owner: %w", err)
		}
	}

	// The app key owns its bucket, so anything it changed is undone on every pass.
	api, err := c.gateway.Bucket(acc, b.BackendBucket)
	if err != nil {
		return err
	}
	if err := api.DeleteBucketPolicy(ctx); err != nil {
		return err
	}
	if err := api.ResetACL(ctx); err != nil {
		return err
	}
	if origin == "" {
		err = api.DeleteCORS(ctx)
	} else {
		err = api.PutCORS(ctx, []objectstore.CORSRule{objectstore.UploadCORSRule(origin)})
	}
	if err != nil {
		return err
	}
	return c.store.SetBackupTargetEndpoint(ctx, b.TargetID, c.endpoint())
}

func (c *Controller) deleteBucket(ctx context.Context, admin AdminAPI, root objectstore.Account, seen observed, b store.StorageBucket) error {
	if _, exists := seen.owners[b.BackendBucket]; exists {
		api, err := c.gateway.Bucket(root, b.BackendBucket)
		if err != nil {
			return err
		}
		if b.Purge {
			if _, err := api.DeletePrefix(ctx, ""); err != nil {
				return fmt.Errorf("purge: %w", err)
			}
		}
		err = api.DeleteBucket(ctx)
		if errors.Is(err, objectstore.ErrBucketNotEmpty) {
			if err := c.store.CancelStorageBucketDelete(ctx, b.ID, notEmptyText); err != nil {
				return fmt.Errorf("cancel delete: %w", err)
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
	service := store.BackupTargetSecretsKey(b.TargetID)
	ok, err := c.secrets.Exists(ctx, service, AccessKeyEnvKey)
	if err != nil {
		return fmt.Errorf("check credential: %w", err)
	}
	if ok {
		access, err := c.secrets.Resolve(ctx, service, AccessKeyEnvKey)
		if err != nil {
			return fmt.Errorf("resolve access key: %w", err)
		}
		if seen.accounts[access] {
			if err := admin.DeleteAccount(ctx, access); err != nil {
				return fmt.Errorf("delete account: %w", err)
			}
		}
	}
	return c.store.DeleteBuiltinBucket(ctx, b.ID)
}

// syncNetworks joins the gateway to the private network of every bound app and leaves all others,
// so a deleted app's network can still be removed. waiting means a bound app has no network yet.
func (c *Controller) syncNetworks(ctx context.Context, state *docker.ContainerState, buckets []store.StorageBucket) (waiting bool, err error) {
	if c.appNetwork == nil || state == nil {
		return false, nil
	}
	bindings, err := c.store.ListStorageBucketBindings(ctx, "")
	if err != nil {
		return false, fmt.Errorf("list bindings: %w", err)
	}
	live := map[string]bool{}
	for _, b := range buckets {
		live[b.ID] = b.State != store.BucketStateDeleting
	}
	want := map[string]bool{}
	var errs []error
	for _, l := range bindings {
		if !live[l.Bucket.ID] {
			continue
		}
		network, err := c.appNetwork(ctx, l.AppName)
		if err != nil || network == "" {
			continue // the app is gone or not placed yet
		}
		want[network] = true
	}
	// The application controller creates app networks, with its own ownership labels.
	for network := range want {
		if err := c.runtime.NetworkConnect(ctx, network, state.ID); err != nil {
			waiting = true
		}
	}
	marker := strings.TrimSuffix(ContainerName(c.prefix), "-objects") + "-app-"
	for _, n := range state.Networks {
		if strings.HasPrefix(n.Name, marker) && !want[n.Name] {
			if err := c.runtime.NetworkDisconnect(ctx, n.Name, state.ID, false); err != nil {
				errs = append(errs, fmt.Errorf("disconnect %q: %w", n.Name, err))
			}
		}
	}
	return waiting, errors.Join(errs...)
}

func (c *Controller) dashboardOrigin(ctx context.Context) string {
	raw, err := c.store.GetDashboardURL(ctx)
	if err != nil {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func ready(reason string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: reason,
	}}}
}

func notReady(reason string, err error) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reason, Message: err.Error(),
	}}}
}
