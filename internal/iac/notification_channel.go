package iac

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

const channelsPath = "/api/v1/notification-channels"

// channelSecretFields pairs a spec field holding a secret reference with its API field.
var channelSecretFields = []struct{ field, wire string }{{"url", "notify_url"}, {"interactiveSecret", "interactive_secret"}}

type channelSecretRef struct {
	SecretRef string `yaml:"secretRef"`
}

type notificationChannelSpec struct {
	Type                     string            `yaml:"type"`
	Enabled                  *bool             `yaml:"enabled"`
	Project                  string            `yaml:"project"`
	MessageTemplate          string            `yaml:"messageTemplate"`
	NotifyDeviceLogin        bool              `yaml:"notifyDeviceLogin"`
	NotifyDeviceLoginExpired bool              `yaml:"notifyDeviceLoginExpired"`
	InteractiveApprovals     bool              `yaml:"interactiveApprovals"`
	URL                      *channelSecretRef `yaml:"url"`
	InteractiveSecret        *channelSecretRef `yaml:"interactiveSecret"`
}

func buildNotificationChannel(d *Document, r *Resource, s *issueSink) {
	// ref: 902f8d3b084b
	var sp notificationChannelSpec
	decodeSpec(d, &sp, s)
	if strings.TrimSpace(sp.Type) == "" {
		s.at("spec.type", "type is required: the kind of channel, such as slack, email or generic")
	}
	tpl := strings.TrimSpace(sp.MessageTemplate)
	if len([]rune(tpl)) > store.MaxMessageTemplateLen {
		s.at("spec.messageTemplate", "messageTemplate is longer than %d characters", store.MaxMessageTemplateLen)
	}
	r.Fields = channelFields(sp.Type, sp.Enabled == nil || *sp.Enabled, sp.Project, tpl, sp.NotifyDeviceLogin, sp.NotifyDeviceLoginExpired, sp.InteractiveApprovals)
	for field, ref := range map[string]*channelSecretRef{"url": sp.URL, "interactiveSecret": sp.InteractiveSecret} {
		if ref == nil {
			continue
		}
		if ref.SecretRef == "" {
			s.at("spec."+field, "secretRef is required: documents never hold the value itself")
			continue
		}
		r.Fields[field] = map[string]any{secretRefKey: ref.SecretRef}
		r.SecretRefs = append(r.SecretRefs, ref.SecretRef)
	}
	r.SecretRefs = sortedUnique(r.SecretRefs)
}

func channelFields(kind string, enabled bool, project, template string, deviceLogin, deviceExpired, approvals bool) map[string]any {
	f := map[string]any{"type": kind, "enabled": enabled, "notifyDeviceLogin": deviceLogin,
		"notifyDeviceLoginExpired": deviceExpired, "interactiveApprovals": approvals}
	putIf(f, "project", project)
	putIf(f, "messageTemplate", template)
	return f
}

func (st *State) projectName(id string) string { return st.projectsByID[id].Name }

// liveChannelFields renders a listed channel in file spelling. The URL is a credential and is never read back.
func liveChannelFields(st *State, c wireChannel) map[string]any {
	return channelFields(c.Kind, c.Enabled, st.projectName(c.ProjectID), c.MessageTemplate,
		c.NotifyDeviceLogin, c.NotifyDeviceLoginExpired, c.InteractiveApprovals)
}

// channelBody builds the full-replace request; secrets come only from the values supplied to apply.
func channelBody(x *executor, r *Resource, live *wireChannel) (map[string]any, error) {
	f := r.Fields
	body := map[string]any{"name": r.Name, "kind": f["type"], "enabled": f["enabled"],
		"message_template": stringField(f, "messageTemplate"), "notify_device_login": f["notifyDeviceLogin"],
		"notify_device_login_expired": f["notifyDeviceLoginExpired"], "interactive_approvals": f["interactiveApprovals"]}
	if project := stringField(f, "project"); project != "" {
		id, err := x.projectID(project)
		if err != nil {
			return nil, err
		}
		body["project_id"] = id
	}
	// Sending back the listed target, masked or not, keeps the stored URL.
	if live != nil {
		body["notify_url"] = live.NotifyURL
	}
	for _, sf := range channelSecretFields {
		ref, _ := f[sf.field].(map[string]any)
		if name := textOf(ref, secretRefKey); name != "" {
			if v, ok := lookupSecret(x.opts.Secrets, r.Name, name); ok {
				body[sf.wire] = v
			}
		}
	}
	return body, nil
}

// planNotificationChannel creates or updates only; a channel is never deleted from files.
func (p *planner) planNotificationChannel(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "channels") {
		return
	}
	if p.st.channelDupes[r.Name] {
		p.fail(r, "more than one notification channel is named %q; rename them so the file can point at one", r.Name)
		return
	}
	if project := stringField(r.Fields, "project"); project != "" && !p.projectKnown(project) {
		p.fail(r, "project %q does not exist and is not declared in the files", project)
		return
	}
	supplied := func(field string) (string, bool) {
		ref, _ := r.Fields[field].(map[string]any)
		name := textOf(ref, secretRefKey)
		if name == "" {
			return "", false
		}
		_, ok := p.secretValue(r.Name, name)
		return name, ok
	}
	want := map[string]any{}
	for k, v := range r.Fields {
		if k != "url" && k != "interactiveSecret" {
			want[k] = v
		}
	}
	live, ok := p.st.channelList[r.Name]
	kind := stringField(r.Fields, "type")
	urlName, urlGiven := supplied("url")
	// A new channel or a new type has no stored URL to keep; browser push has none at all.
	if (!ok || live.Kind != kind) && !urlGiven && kind != store.NotifyKindWebpush {
		p.failCode(r, CodeRefSecretMissing, "spec.url needs a secretRef with a value (secret flag) to set the URL of this channel%s", refHint(urlName))
		return
	}
	var changes []FieldChange
	if ok {
		changes, _ = diffFields(want, liveChannelFields(p.st, live), nil, false)
	} else {
		changes = addAll(want, nil)
	}
	for _, sf := range channelSecretFields {
		if _, given := supplied(sf.field); given {
			changes = append(changes, FieldChange{Path: sf.field, Op: OpChange, New: hiddenValue})
		}
	}
	if !ok {
		p.add(r, ActionCreate, changes, nil, func(ctx context.Context, x *executor) error {
			body, err := channelBody(x, r, nil)
			if err != nil {
				return err
			}
			var made wireChannel
			if err := x.do(ctx, http.MethodPost, channelsPath, body, &made); err != nil {
				return err
			}
			x.st.channels[r.Name] = made.ID
			return nil
		})
		return
	}
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	p.add(r, ActionUpdate, changes, nil, func(ctx context.Context, x *executor) error {
		body, err := channelBody(x, r, &live)
		if err != nil {
			return err
		}
		return x.do(ctx, http.MethodPut, channelsPath+"/"+esc(live.ID), body, nil)
	})
}

func refHint(name string) string {
	if name == "" {
		return ""
	}
	return fmt.Sprintf("; no value was given for %s", name)
}

var secretNameUnsafe = regexp.MustCompile(`[^A-Z0-9]+`)

// channelSecretName is the reference an export writes so a fresh install knows what to supply.
func channelSecretName(channel, suffix string) string {
	n := secretNameUnsafe.ReplaceAllString(strings.ToUpper(channel), "_")
	return "CHANNEL_" + strings.Trim(n, "_") + "_" + suffix
}

var channelNameRe = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// notificationChannels writes one document per channel, with references in place of its credentials.
func (e *exporter) notificationChannels(ctx context.Context, l loader) error {
	if err := l.channels(ctx); err != nil {
		return err
	}
	if err, denied := e.st.denied["channels"]; denied && !IsUnavailable(err) {
		e.warns = append(e.warns, "notification channels are not exported; how many exist is unknown")
		return nil
	}
	for _, name := range sortedKeys(e.st.channelList) {
		c := e.st.channelList[name]
		project := e.st.projectName(c.ProjectID)
		if c.Kind == "" || (e.opts.Project != "" && project != e.opts.Project) {
			continue
		}
		if e.st.channelDupes[name] || !channelNameRe.MatchString(name) || (c.ProjectID != "" && project == "") {
			e.warns = append(e.warns, fmt.Sprintf("notification channel %q was not exported: its name is repeated or not usable in a file, or its project cannot be read", name))
			continue
		}
		spec := liveChannelFields(e.st, c)
		if c.Kind != store.NotifyKindWebpush {
			spec["url"] = map[string]any{secretRefKey: channelSecretName(name, "URL")}
		}
		if c.InteractiveApprovals {
			spec["interactiveSecret"] = map[string]any{secretRefKey: channelSecretName(name, "SIGNING_SECRET")}
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindNotificationChannel, Metadata: outMeta{Name: name}, Spec: spec})
	}
	return nil
}
