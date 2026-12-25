package iac

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// gpuCount writes every GPU as "all", the only form a document accepts for it.
type gpuCount int

func (c gpuCount) value() any {
	// ref: ddd821788bf7
	if c == spec.GPUAll {
		return "all"
	}
	return int(c)
}

// MarshalJSON renders the document form.
func (c gpuCount) MarshalJSON() ([]byte, error) { return json.Marshal(c.value()) }

// MarshalYAML renders the document form.
func (c gpuCount) MarshalYAML() (any, error) { return c.value(), nil }

// UnmarshalJSON reads what MarshalJSON wrote.
func (c *gpuCount) UnmarshalJSON(raw []byte) error {
	if string(raw) == `"all"` {
		*c = spec.GPUAll
		return nil
	}
	return json.Unmarshal(raw, (*int)(c))
}

type gpuFields struct {
	Count   gpuCount `json:"count,omitempty" yaml:"count,omitempty"`
	Devices []string `json:"devices,omitempty" yaml:"devices,omitempty"`
}

func gpuFrom(count int, devices []string) *gpuFields {
	if count == 0 && len(devices) == 0 {
		return nil
	}
	return &gpuFields{Count: gpuCount(count), Devices: sortedUnique(devices)}
}

func gpuToStore(g *gpuFields) *store.ServiceGPU {
	if g == nil {
		return nil
	}
	return &store.ServiceGPU{Count: int(g.Count), DeviceIDs: g.Devices}
}

// vaultRefPrefix marks a reference into the default Vault, which has no connection name.
const vaultRefPrefix = "vault:"

func isVaultRef(ref string) bool { return strings.HasPrefix(ref, vaultRefPrefix) }

func splitVaultRef(ref string) (path, key string) {
	ref = strings.TrimPrefix(ref, vaultRefPrefix)
	i := strings.LastIndex(ref, "#")
	return ref[:i], ref[i+1:]
}

// vaultRefMapping reads { vault: {path, key} } of an env entry.
func vaultRefMapping(vn *yaml.Node, path string, s *issueSink) (ref string, found bool) {
	n := mapValue(vn, "vault")
	if n == nil {
		return "", false
	}
	var in struct {
		Path string `yaml:"path"`
		Key  string `yaml:"key"`
	}
	if err := n.Decode(&in); err != nil || in.Path == "" || in.Key == "" || strings.Contains(in.Key, "#") {
		s.at(path, "a vault reference needs a path and a key")
		return "", true
	}
	return vaultRefPrefix + in.Path + "#" + in.Key, true
}

// secretRefBody is the vault-env request for either kind of reference.
func secretRefBody(ref string) map[string]string {
	if !isVaultRef(ref) {
		return map[string]string{"ref": ref}
	}
	path, key := splitVaultRef(ref)
	return map[string]string{"path": path, "key": key}
}

// secretRefDoc is the document form of a reference.
func secretRefDoc(ref string) any {
	if !isVaultRef(ref) {
		return ref
	}
	path, key := splitVaultRef(ref)
	return map[string]map[string]string{"vault": {"path": path, "key": key}}
}

// keepLiveVaultRefs hides Vault references the document does not declare from
// the diff, so a prune written before files could hold them never drops one.
func keepLiveVaultRefs(live, want map[string]any) (kept bool) {
	have := blockOf(live, "secretRefs")
	declared := blockOf(want, "secretRefs")
	for k, v := range have {
		ref, _ := v.(string)
		if _, ok := declared[k]; !ok && isVaultRef(ref) {
			delete(have, k)
			kept = true
		}
	}
	return kept
}

// snapshotFields is spec.preDeploySnapshot. Target is the name of a backup target.
type snapshotFields struct {
	Mode   string `json:"mode" yaml:"mode"`
	Target string `json:"target,omitempty" yaml:"target,omitempty"`
}

type wireSnapshot struct {
	Mode     string `json:"mode"`
	TargetID string `json:"target_id"`
}

func snapshotKey(app string) string { return "predeploy-snapshot/" + app }

func buildSnapshot(in *snapshotFields, s *issueSink) *snapshotFields {
	if in == nil {
		return nil
	}
	if !slices.Contains([]string{store.PredeployModeOff, store.PredeployModeOn, store.PredeployModeRequire}, in.Mode) {
		s.at("spec.preDeploySnapshot.mode", "mode must be off, on or require")
	}
	return in
}

// needsBackupTargets reports whether a resource names a backup target.
func needsBackupTargets(r *Resource) bool {
	switch r.Kind {
	case KindDatabase:
		return r.Fields["backup"] != nil
	case KindApp:
		return r.Fields["preDeploySnapshot"] != nil
	}
	return false
}

func (l loader) snapshotOf(ctx context.Context, app string) error {
	la, ok := l.st.apps[app]
	if !ok {
		return nil
	}
	var res wireSnapshot
	if err := l.get(ctx, "/api/v1/apps/"+esc(app)+"/predeploy-snapshot", &res); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return l.st.note(snapshotKey(app), fmt.Errorf("read the pre-deploy snapshot policy of %s: %w", app, err))
	}
	la.snapshot = &res
	return nil
}

// planSnapshot returns the body to save, nil when nothing changes, and puts the
// comparable live policy into liveMap.
func (p *planner) planSnapshot(r *Resource, f, liveMap map[string]any, live *liveApp) (body map[string]string, mark string, ok bool) {
	want := blockOf(f, "preDeploySnapshot")
	if want == nil {
		return nil, "", true
	}
	if err, denied := p.st.denied[snapshotKey(r.Name)]; denied {
		p.failCode(r, CodeReadFailed, "the pre-deploy snapshot policy of app %s cannot be read: %v", r.Name, err)
		return nil, "", false
	}
	mode, target := stringField(want, "mode"), stringField(want, "target")
	var cur wireSnapshot
	if live != nil && live.snapshot != nil {
		cur = *live.snapshot
	}
	if cur.Mode == "" {
		cur.Mode = store.PredeployModeOff
	}
	targetID := cur.TargetID
	if target != "" {
		if err, denied := p.st.denied["backup-targets"]; denied {
			p.failCode(r, CodePermissionDenied, "backup targets are not readable: %v", err)
			return nil, "", false
		}
		t, known := p.st.backupTargets[target]
		if !known {
			p.failCode(r, CodeInvalidDocument, "backup target %q does not exist; create it first (backup-targets)", target)
			return nil, "", false
		}
		targetID = t.ID
	}
	if live != nil {
		have := map[string]any{"mode": cur.Mode}
		if target != "" && cur.TargetID != "" {
			have["target"] = p.st.backupTargetNames[cur.TargetID]
		}
		liveMap["preDeploySnapshot"] = have
	}
	if live != nil && cur.Mode == mode && cur.TargetID == targetID {
		return nil, "", true
	}
	if cur.Mode != store.PredeployModeOff && mode == store.PredeployModeOff || cur.Mode == store.PredeployModeRequire && mode == store.PredeployModeOn {
		mark = fmt.Sprintf("lowers the pre-deploy snapshot from %s to %s", cur.Mode, mode)
	}
	if cur.Mode != store.PredeployModeOff && mode != store.PredeployModeOff && cur.TargetID != "" && cur.TargetID != targetID {
		swap := fmt.Sprintf("moves the pre-deploy snapshot from backup target %s to %s", cmp.Or(p.st.backupTargetNames[cur.TargetID], cur.TargetID), target)
		mark = strings.TrimPrefix(mark+", "+swap, ", ")
	}
	if p.opts.SnapshotAccess != nil && !p.permitted(r, p.opts.SnapshotAccess(p.appTarget(r))) {
		return nil, "", false
	}
	return map[string]string{"mode": mode, "target_id": targetID}, mark, true
}

func (x *executor) syncSnapshot(ctx context.Context, app string, body map[string]string, weak string) error {
	if body == nil {
		return nil
	}
	if err := x.do(ctx, http.MethodPut, "/api/v1/apps/"+esc(app)+"/predeploy-snapshot", body, nil); err != nil {
		return fmt.Errorf("set the pre-deploy snapshot policy: %w", err)
	}
	if weak != "" {
		x.weakened = append(x.weakened, weak)
	}
	return nil
}
