package spec

import (
	"fmt"
	"strings"
)

// ReservedLabelPrefix is the Docker label key namespace no operator-
// supplied custom label may use, keeping it open for this platform's own
// bookkeeping labels (none exist yet: today a service's containers are
// found purely by name pattern, internal/reconcile/application's
// ContainerName/ownsContainer, not by label). It's a fixed, brand-
// independent string on purpose, not derived from brand.ShortName:
// brand.ShortName is runtime-configurable (APP_BRAND_SHORT_NAME), and a
// validation boundary keyed to a value that can change between deploys
// would make a previously-valid app.yaml unpredictably valid or invalid
// depending on unrelated brand config. It also has to hold for
// cmd/levelrail-cli, which validates a local app.yaml with no server
// connection and therefore no brand config to consult at all. This
// package stays decoupled from internal/brand for the same reason
// DiscoverPath (discover.go) does.
const ReservedLabelPrefix = "platform-reserved."

// InstanceLabelKey is the Docker label key every container, network, and
// volume this control-plane instance creates gets stamped with, set to
// its own persistent instance ID (store.GetOrCreateInstanceID). Two
// separate control-plane instances (two installs, or a dev and a prod
// instance) can end up sharing one Docker daemon; without this, a
// brand-labeled or brand-namespaced resource alone doesn't say which
// instance created it, so one instance's stale-resource cleanup could
// mistake the other's live resource for its own garbage and remove it.
// Under ReservedLabelPrefix so no operator-supplied label can collide
// with or spoof it (ValidateLabels below already rejects that prefix).
const InstanceLabelKey = ReservedLabelPrefix + "instance"

// AppLabelKey names the app a container belongs to, so a volume adoption
// check can tell whose container uses a volume. Under the reserved prefix,
// so an operator label cannot spoof it.
const AppLabelKey = ReservedLabelPrefix + "app"

// DeployURLLabelKey marks a container of a retained deploy copy, so a sweep
// can find copies whose database row is gone.
const DeployURLLabelKey = ReservedLabelPrefix + "deploy-url"

// IncarnationLabelKey names which life of an app name created a container,
// so a recreated app never adopts an older life's container.
const IncarnationLabelKey = ReservedLabelPrefix + "incarnation"

// SupersedesLabelKey is set on a new release's containers to the release it
// replaced, so `docker ps` shows which older container is the held previous
// release rather than a stray duplicate. Docker cannot relabel a running
// container, so the marker lives on the successor.
const SupersedesLabelKey = ReservedLabelPrefix + "supersedes"

// Sanity limits on custom labels: a genuine safety bound against
// unbounded container metadata growth, not a business threshold, so a
// fixed constant is appropriate here (the project's "no hardcoded
// thresholds" rule targets values a deployment might reasonably need to
// tune, like a retention window or a rate limit; a handful of operator
// hand-written monitoring/tooling labels per service isn't that). Docker
// itself doesn't publish an official label count/size limit, so these
// are chosen generously enough for real use (a monitoring agent or log
// shipper typically wants a handful of keys) while still bounding how
// much metadata one service can accumulate.
const (
	MaxLabels           = 32
	MaxLabelKeyLength   = 255
	MaxLabelValueLength = 4096
)

// ValidateLabels checks labels against the rules above: reserved prefix,
// empty keys, and the sanity limits. Exported so internal/api's
// validateAppResource can run the identical check on API-sourced labels
// (which bypass Parse/Validate entirely, they're never described in
// app.yaml), the same "define once here, both layers call it" shape
// StrategyRolling/StrategyRecreate/StrategyBlueGreen already establish
// for the API layer to reference rather than re-derive.
func ValidateLabels(labels map[string]string) error {
	if len(labels) > MaxLabels {
		return fmt.Errorf("spec: at most %d custom labels are allowed, got %d", MaxLabels, len(labels))
	}
	for key, value := range labels {
		if key == "" {
			return fmt.Errorf("spec: label key must not be empty")
		}
		if len(key) > MaxLabelKeyLength {
			return fmt.Errorf("spec: label key %q exceeds %d characters", key, MaxLabelKeyLength)
		}
		if len(value) > MaxLabelValueLength {
			return fmt.Errorf("spec: label %q value exceeds %d characters", key, MaxLabelValueLength)
		}
		if strings.HasPrefix(key, ReservedLabelPrefix) {
			return fmt.Errorf("spec: label key %q uses the reserved prefix %q", key, ReservedLabelPrefix)
		}
	}
	return nil
}

// NoSharedEnvLabel keeps organization and project shared env and secrets out of a service that
// still belongs to a project, such as a pull request copy of a stack.
const NoSharedEnvLabel = ReservedLabelPrefix + "no-shared-env"

// NoSharedDatabaseEnvLabel drops database connection settings from the organization and project env
// a preview or branch copy inherits, so it cannot reach the production database.
const NoSharedDatabaseEnvLabel = ReservedLabelPrefix + "no-shared-database-env"

// NoRegistryMatchLabel keeps a service from pulling with a stored registry credential it does not name.
const NoRegistryMatchLabel = ReservedLabelPrefix + "no-registry-match"
