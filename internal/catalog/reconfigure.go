package catalog

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const domainsExtension = "x-levelrail-domains"

// Answer is one install setting as the installed file holds it now.
type Answer struct {
	Key         string
	Label       string
	Description string
	Secret      bool
	Value       string
	// Generated values are made by the platform and stay unless replaced.
	Generated bool
	// Editable is false when the setting's lines were removed or rewritten by hand.
	Editable bool
	// File marks a config file input: Value is the whole file.
	File bool
}

// fileNode is the content of the config or secret entry addFiles made for p, nil when it was removed.
func fileNode(root *yaml.Node, p EnvPrompt) *yaml.Node {
	// ref: 122a4247c9ee
	kind := "configs"
	if p.Secret {
		kind = "secrets"
	}
	return mapValue(mapValue(mapValue(root, kind), "lr_file_"+strings.ToLower(p.Key)), "content")
}

// AnswerChange is one line of the installed file a reconfigure rewrites.
type AnswerChange struct {
	Key    string
	Path   string
	From   string
	To     string
	Secret bool
}

// templateSlot is one template scalar holding prompts, matched to the installed scalar.
type templateSlot struct {
	path     string
	template string
	node     *yaml.Node
}

func (m Manifest) editablePrompt(key string) (EnvPrompt, bool) {
	for _, p := range m.Env {
		if p.Key == key && !p.isFile() {
			return p, true
		}
	}
	return EnvPrompt{}, false
}

func (m Manifest) slotKeys(s string) []string {
	var keys []string
	for _, tok := range placeholderPattern.FindAllStringSubmatch(s, -1) {
		if _, ok := m.editablePrompt(tok[1]); ok {
			keys = append(keys, tok[1])
		}
	}
	return keys
}

// matchSlot reads the prompt values out of installed, false when its shape was edited.
func (m Manifest) matchSlot(template, installed string) (map[string]string, bool) {
	var pattern strings.Builder
	var keys []string
	pattern.WriteString(`(?s)^`)
	last := 0
	for _, loc := range placeholderPattern.FindAllStringSubmatchIndex(template, -1) {
		key := template[loc[2]:loc[3]]
		if _, ok := m.editablePrompt(key); !ok {
			continue
		}
		pattern.WriteString(regexp.QuoteMeta(template[last:loc[0]]))
		pattern.WriteString(`(.*?)`)
		keys = append(keys, key)
		last = loc[1]
	}
	pattern.WriteString(regexp.QuoteMeta(template[last:]) + `$`)
	got := regexp.MustCompile(pattern.String()).FindStringSubmatch(installed)
	if got == nil {
		return nil, false
	}
	values := map[string]string{}
	for i, k := range keys {
		if prev, ok := values[k]; ok && prev != got[i+1] {
			return nil, false
		}
		values[k] = got[i+1]
	}
	return values, true
}

// matchFollowing is matchSlot that also reads a line whose domain default an operator value replaced.
func (m Manifest) matchFollowing(template, installed string) (map[string]string, bool) {
	if got, ok := m.matchSlot(template, installed); ok {
		return got, true
	}
	return m.matchSlot(domainDefaultPattern.ReplaceAllString(template, "$1"), installed)
}

// entryName keys a "NAME=value" list entry, so reordering by hand does not break matching.
func entryName(s string) (string, bool) {
	name, _, ok := strings.Cut(s, "=")
	return name, ok
}

func (m Manifest) slots(tpl, installed *yaml.Node, path string, out *[]templateSlot) {
	if tpl == nil || installed == nil || tpl.Kind != installed.Kind {
		return
	}
	switch tpl.Kind {
	case yaml.DocumentNode:
		if len(tpl.Content) > 0 && len(installed.Content) > 0 {
			m.slots(tpl.Content[0], installed.Content[0], path, out)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(tpl.Content); i += 2 {
			key := tpl.Content[i].Value
			m.slots(tpl.Content[i+1], mappingValue(installed, key), strings.TrimPrefix(path+"."+key, "."), out)
		}
	case yaml.SequenceNode:
		for i, item := range tpl.Content {
			m.slots(item, sequenceMatch(item, installed, i), fmt.Sprintf("%s[%d]", path, i), out)
		}
	case yaml.ScalarNode:
		if len(m.slotKeys(tpl.Value)) > 0 {
			*out = append(*out, templateSlot{path: path, template: tpl.Value, node: installed})
		}
	}
}

func sequenceMatch(item, installed *yaml.Node, i int) *yaml.Node {
	if item.Kind == yaml.ScalarNode {
		if name, ok := entryName(item.Value); ok {
			for _, c := range installed.Content {
				if n, ok := entryName(c.Value); ok && n == name {
					return c
				}
			}
			return nil
		}
	}
	if i < len(installed.Content) {
		return installed.Content[i]
	}
	return nil
}

func (m Manifest) parsePair(installed []byte) (*yaml.Node, []templateSlot, error) {
	var tpl, doc yaml.Node
	if err := yaml.Unmarshal([]byte(m.Compose), &tpl); err != nil {
		return nil, nil, fmt.Errorf("template %s: parse compose: %w", m.ID, err)
	}
	if err := yaml.Unmarshal(installed, &doc); err != nil {
		return nil, nil, fmt.Errorf("template %s: parse installed compose: %w", m.ID, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("template %s: installed compose file is empty", m.ID)
	}
	var slots []templateSlot
	m.slots(&tpl, &doc, "", &slots)
	return &doc, slots, nil
}

// InstalledAnswers reads the current settings and domains back out of an installed file.
func (m Manifest) InstalledAnswers(installed []byte) ([]Answer, map[string]string, error) {
	doc, slots, err := m.parsePair(installed)
	if err != nil {
		return nil, nil, err
	}
	values, generated := map[string]string{}, map[string]bool{}
	for _, s := range slots {
		got, ok := m.matchFollowing(s.template, s.node.Value)
		if !ok {
			continue
		}
		for k, v := range got {
			generated[k] = strings.HasPrefix(v, "${SERVICE_")
			if interpolatedPath(s.path) {
				v = unescapeUserValue(v)
			}
			values[k] = v
		}
	}
	answers := make([]Answer, 0, len(m.Env))
	for _, p := range m.Env {
		if p.isFile() {
			a := Answer{Key: p.Key, Label: p.Label, Description: p.Description, Secret: p.Secret, File: true}
			if n := fileNode(doc.Content[0], p); n != nil {
				a.Value, a.Editable = n.Value, true
			}
			answers = append(answers, a)
			continue
		}
		v, found := values[p.Key]
		a := Answer{Key: p.Key, Label: p.Label, Description: p.Description, Secret: p.Secret, Value: v, Editable: found}
		if generated[p.Key] {
			a.Value, a.Generated = "", true
		}
		answers = append(answers, a)
	}
	domains := map[string]string{}
	if ext := mappingValue(doc.Content[0], domainsExtension); ext != nil {
		for i := 0; i+1 < len(ext.Content); i += 2 {
			domains[ext.Content[i].Value] = ext.Content[i+1].Value
		}
	}
	return answers, domains, nil
}

// Reconfigure rewrites only the lines holding a changed setting or domain; hand edits elsewhere stay.
// A domain set to "" is removed. kept lists paths left alone because they were edited by hand.
func (m Manifest) Reconfigure(installed []byte, env, domains map[string]string) (body []byte, changes []AnswerChange, kept []string, err error) {
	doc, slots, err := m.parsePair(installed)
	if err != nil {
		return nil, nil, nil, err
	}
	env = maps.Clone(env)
	fileChanges, err := m.reconfigureFiles(doc.Content[0], env)
	if err != nil {
		return nil, nil, nil, err
	}
	changes = fileChanges
	for k := range env {
		if _, ok := m.editablePrompt(k); !ok {
			return nil, nil, nil, fmt.Errorf("template %s has no setting %q that can change", m.ID, k)
		}
	}
	applied := map[string]bool{}
	for _, s := range slots {
		wanted := slices.DeleteFunc(m.slotKeys(s.template), func(k string) bool { _, ok := env[k]; return !ok })
		if len(wanted) == 0 {
			continue
		}
		values, ok := m.matchFollowing(s.template, s.node.Value)
		if !ok {
			kept = append(kept, s.path)
			continue
		}
		secret := false
		for _, k := range wanted {
			applied[k] = true
			p, _ := m.editablePrompt(k)
			switch {
			case !interpolatedPath(s.path):
				values[k] = env[k]
			case env[k] != unescapeUserValue(values[k]):
				// An unchanged answer keeps its text, so it keeps its meaning.
				values[k] = p.composeValue(env[k])
			}
			secret = secret || p.Secret
		}
		if next := expandPlaceholders(followDomain(s.template, m.overridden(values)), values); next != s.node.Value {
			changes = append(changes, AnswerChange{Key: wanted[0], Path: s.path, From: s.node.Value, To: next, Secret: secret})
			s.node.Value = next
		}
	}
	for k := range env {
		if !applied[k] {
			return nil, nil, nil, fmt.Errorf("setting %q cannot be changed here: its lines were edited by hand, edit the compose file instead", k)
		}
	}
	more, err := m.reconfigureDomains(doc.Content[0], domains)
	if err != nil {
		return nil, nil, nil, err
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("template %s: encode compose: %w", m.ID, err)
	}
	return out, append(changes, more...), kept, nil
}

// reconfigureFiles rewrites changed file inputs and takes their keys out of env.
func (m Manifest) reconfigureFiles(root *yaml.Node, env map[string]string) ([]AnswerChange, error) {
	var changes []AnswerChange
	for _, p := range m.Env {
		body, ok := env[p.Key]
		if !p.isFile() || !ok {
			continue
		}
		delete(env, p.Key)
		n := fileNode(root, p)
		if n == nil {
			return nil, fmt.Errorf("setting %q cannot be changed here: the file was removed by hand, edit the compose file instead", p.Key)
		}
		if body == "" {
			return nil, fmt.Errorf("setting %q: a file cannot be empty", p.Key)
		}
		if body == n.Value {
			continue
		}
		changes = append(changes, AnswerChange{Key: p.Key, Path: p.Path, From: n.Value, To: body, Secret: p.Secret})
		n.Value, n.Style = body, 0
		if strings.Contains(body, "\n") {
			n.Style = yaml.LiteralStyle
		}
	}
	return changes, nil
}

func (m Manifest) reconfigureDomains(root *yaml.Node, domains map[string]string) ([]AnswerChange, error) {
	if len(domains) == 0 {
		return nil, nil
	}
	ext := mappingValue(root, domainsExtension)
	if ext == nil {
		ext = &yaml.Node{Kind: yaml.MappingNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: domainsExtension}, ext)
	}
	services := make([]string, 0, len(domains))
	for s := range domains {
		services = append(services, s)
	}
	slices.Sort(services)
	var changes []AnswerChange
	for _, svc := range services {
		host := domains[svc]
		old := ""
		if n := mappingValue(ext, svc); n != nil {
			old = n.Value
		}
		if old == host {
			continue
		}
		if !m.offersDomain(svc) {
			return nil, fmt.Errorf("template %s does not offer a domain for service %q", m.ID, svc)
		}
		if host != "" && !hostnamePattern.MatchString(host) {
			return nil, fmt.Errorf("domain %q is not a valid hostname", host)
		}
		switch {
		case host == "":
			mappingDelete(ext, svc)
		case old != "":
			mappingValue(ext, svc).Value = host
		default:
			ext.Content = append(ext.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: svc}, &yaml.Node{Kind: yaml.ScalarNode, Value: host})
		}
		changes = append(changes, AnswerChange{Key: svc, Path: domainsExtension + "." + svc, From: old, To: host})
	}
	if len(ext.Content) == 0 {
		mappingDelete(root, domainsExtension)
	}
	return changes, nil
}
