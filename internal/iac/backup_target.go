package iac

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const backupTargetsPath = "/api/v1/backup-targets"

var backupTargetProviders = []string{"aws", "r2", "custom", "sftp", "webdav", "azure", "local", "share"}

// backupTargetSecretFields pairs a spec field holding a secret reference with its API field and export suffix.
var backupTargetSecretFields = []struct{ field, wire, suffix string }{
	{"accessKeyId", "access_key_id", "ACCESS_KEY_ID"},
	{"secretAccessKey", "secret_access_key", "SECRET_ACCESS_KEY"},
	{"privateKey", "private_key", "PRIVATE_KEY"},
	{"privateKeyPassphrase", "private_key_passphrase", "PRIVATE_KEY_PASSPHRASE"},
	{"caBundle", "ca_bundle", "CA_BUNDLE"},
}

// backupTargetWire maps a plain spec field to its API field.
var backupTargetWire = map[string]string{"provider": "provider", "endpoint": "endpoint", "region": "region", "bucket": "bucket",
	"hostKey": "host_key", "shareId": "share_id", "useConnection": "use_connection",
	"encryptDumps": "encrypt_dumps", "incrementalVolumes": "incremental_volumes"}

type backupTargetSpec struct {
	Provider             string            `yaml:"provider"`
	Endpoint             string            `yaml:"endpoint"`
	Region               string            `yaml:"region"`
	Bucket               string            `yaml:"bucket"`
	HostKey              string            `yaml:"hostKey"`
	ShareID              string            `yaml:"shareId"`
	UseConnection        string            `yaml:"useConnection"`
	EncryptDumps         *bool             `yaml:"encryptDumps"`
	IncrementalVolumes   *bool             `yaml:"incrementalVolumes"`
	AccessKeyID          *channelSecretRef `yaml:"accessKeyId"`
	SecretAccessKey      *channelSecretRef `yaml:"secretAccessKey"`
	PrivateKey           *channelSecretRef `yaml:"privateKey"`
	PrivateKeyPassphrase *channelSecretRef `yaml:"privateKeyPassphrase"`
	CABundle             *channelSecretRef `yaml:"caBundle"`
}

func buildBackupTarget(d *Document, r *Resource, s *issueSink) {
	// ref: c177418b4987
	var sp backupTargetSpec
	decodeSpec(d, &sp, s)
	if !slices.Contains(backupTargetProviders, sp.Provider) {
		s.at("spec.provider", "provider must be one of %s", strings.Join(backupTargetProviders, ", "))
	}
	r.Fields = map[string]any{"provider": sp.Provider}
	for k, v := range map[string]string{"endpoint": sp.Endpoint, "region": sp.Region, "bucket": sp.Bucket, "hostKey": sp.HostKey, "shareId": sp.ShareID, "useConnection": sp.UseConnection} {
		putIf(r.Fields, k, v)
	}
	if sp.EncryptDumps != nil {
		r.Fields["encryptDumps"] = *sp.EncryptDumps
	}
	if sp.IncrementalVolumes != nil {
		r.Fields["incrementalVolumes"] = *sp.IncrementalVolumes
	}
	refs := []*channelSecretRef{sp.AccessKeyID, sp.SecretAccessKey, sp.PrivateKey, sp.PrivateKeyPassphrase, sp.CABundle}
	for i, ref := range refs {
		if ref == nil {
			continue
		}
		field := backupTargetSecretFields[i].field
		if ref.SecretRef == "" {
			s.at("spec."+field, "secretRef is required: documents never hold the value itself")
			continue
		}
		if sp.UseConnection != "" {
			s.at("spec."+field, "useConnection cannot be combined with keys")
		}
		r.Fields[field] = map[string]any{secretRefKey: ref.SecretRef}
		r.SecretRefs = append(r.SecretRefs, ref.SecretRef)
	}
	r.SecretRefs = sortedUnique(r.SecretRefs)
}

// liveBackupTargetFields renders a listed target in file spelling; credentials are never listed.
func liveBackupTargetFields(t wireBackupTarget) map[string]any {
	f := map[string]any{"provider": t.Provider, "encryptDumps": t.EncryptDumps, "incrementalVolumes": t.IncrementalVolumes}
	for k, v := range map[string]string{"endpoint": t.Endpoint, "region": t.Region, "bucket": t.Bucket, "hostKey": t.HostKey, "shareId": t.ShareID, "useConnection": t.ConnectionRef} {
		putIf(f, k, v)
	}
	return f
}

// planBackupTarget creates or updates only; a target is never deleted from files.
func (p *planner) planBackupTarget(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "backup-targets") {
		return
	}
	if p.st.backupTargetDupes[r.Name] {
		p.fail(r, "more than one backup target is named %q; rename them so the file can point at one", r.Name)
		return
	}
	given := map[string]bool{}
	for _, sf := range backupTargetSecretFields {
		ref, _ := r.Fields[sf.field].(map[string]any)
		if name := textOf(ref, secretRefKey); name != "" {
			_, given[sf.field] = p.secretValue(r.Name, name)
		}
	}
	want := map[string]any{}
	for k, v := range r.Fields {
		if _, plain := backupTargetWire[k]; plain {
			want[k] = v
		}
	}
	live, ok := p.st.backupTargets[r.Name]
	var changes []FieldChange
	if ok {
		have := liveBackupTargetFields(live)
		// A field the file leaves out keeps its live value.
		for k := range have {
			if _, declared := want[k]; !declared {
				delete(have, k)
			}
		}
		changes, _ = diffFields(want, have, nil, false)
		for _, c := range changes {
			if c.Path == "encryptDumps" || c.Path == "incrementalVolumes" {
				p.fail(r, "%s is set when a backup target is created and is not changed from files", c.Path)
				return
			}
		}
	} else {
		provider := stringField(r.Fields, "provider")
		keyless := provider == "local" || provider == "share" || stringField(r.Fields, "useConnection") != ""
		if !keyless && !given["accessKeyId"] {
			p.failCode(r, CodeRefSecretMissing, "a new %s backup target needs spec.accessKeyId and its key as secretRef values (secret flag)", provider)
			return
		}
		changes = addAll(want, nil)
	}
	for _, sf := range backupTargetSecretFields {
		if given[sf.field] {
			changes = append(changes, FieldChange{Path: sf.field, Op: OpChange, New: hiddenValue})
		}
	}
	if !ok {
		p.add(r, ActionCreate, changes, nil, func(ctx context.Context, x *executor) error {
			var made wireBackupTarget
			if err := x.do(ctx, http.MethodPost, backupTargetsPath, backupTargetBody(x, r, nil), &made); err != nil {
				return err
			}
			x.st.backupTargets[r.Name] = made
			return nil
		})
		return
	}
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	p.add(r, ActionUpdate, changes, nil, func(ctx context.Context, x *executor) error {
		return x.do(ctx, http.MethodPut, backupTargetsPath+"/"+esc(live.ID), backupTargetBody(x, r, &live), nil)
	})
}

// backupTargetBody builds the request. An update is a full replace, so it starts from
// the live destination; keys are sent only when a value was supplied.
func backupTargetBody(x *executor, r *Resource, live *wireBackupTarget) map[string]any {
	body := map[string]any{"name": r.Name}
	fields := map[string]any{}
	if live != nil {
		for k, v := range liveBackupTargetFields(*live) {
			if k != "useConnection" && k != "encryptDumps" && k != "incrementalVolumes" {
				fields[k] = v
			}
		}
	}
	for k, v := range r.Fields {
		fields[k] = v
	}
	for k, wire := range backupTargetWire {
		if v, ok := fields[k]; ok {
			body[wire] = v
		}
	}
	for _, sf := range backupTargetSecretFields {
		ref, _ := r.Fields[sf.field].(map[string]any)
		if name := textOf(ref, secretRefKey); name != "" {
			if v, ok := lookupSecret(x.opts.Secrets, r.Name, name); ok {
				body[sf.wire] = v
			}
		}
	}
	return body
}

// backupTargetDocs writes one document per target, with references in place of its keys.
func (e *exporter) backupTargetDocs(ctx context.Context, l loader) error {
	var all []wireBackupTarget
	err := l.get(ctx, backupTargetsPath, &all)
	// A caller that is not instance wide may be answered with an empty list.
	var nodes []wireNode
	switch {
	case IsNotFound(err) || IsUnavailable(err):
		return nil
	case IsDenied(err) || (err == nil && len(all) == 0 && IsDenied(l.get(ctx, "/api/v1/nodes", &nodes))):
		e.warns = append(e.warns, "backup targets are not exported; how many exist is unknown")
		return nil
	case err != nil:
		return fmt.Errorf("list backup targets: %w", err)
	}
	names := map[string]int{}
	for _, t := range all {
		names[t.Name]++
	}
	for _, t := range all {
		if t.Provider == "" {
			continue
		}
		if names[t.Name] > 1 || !channelNameRe.MatchString(t.Name) {
			e.warns = append(e.warns, fmt.Sprintf("backup target %q was not exported: its name is repeated or not usable in a file", t.Name))
			continue
		}
		spec := liveBackupTargetFields(t)
		if !t.UsesConnection && t.Provider != "local" && t.Provider != "share" {
			for _, sf := range backupTargetSecretFields[:2] {
				n := secretNameUnsafe.ReplaceAllString(strings.ToUpper(t.Name), "_")
				spec[sf.field] = map[string]any{secretRefKey: "BACKUP_" + strings.Trim(n, "_") + "_" + sf.suffix}
			}
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindBackupTarget, Metadata: outMeta{Name: t.Name}, Spec: spec})
	}
	return nil
}
