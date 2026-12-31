package compose

import (
	"bytes"
	"fmt"
	"slices"
	"sort"

	"gopkg.in/yaml.v3"
)

// CloneName pairs a value on the source stack with its value on the copy, To "" when it is dropped.
type CloneName struct {
	Service string `json:"service"`
	From    string `json:"from"`
	To      string `json:"to,omitempty"`
}

// ClonePlan is what copying a compose file under a new app name would create.
type ClonePlan struct {
	Services []CloneName `json:"services"`
	Volumes  []CloneName `json:"volumes"`
	Domains  []CloneName `json:"domains"`
	// GeneratedSecrets is set when the file uses SERVICE_ values, which copied data may depend on.
	GeneratedSecrets bool     `json:"generated_secrets,omitempty"`
	Blockers         []string `json:"blockers,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
}

// PlanClone reads body as deployed under from and reports what deploying it under to creates.
// domain maps one source domain to the copy's, "" to drop it.
func PlanClone(body []byte, from, to string, profiles []string, domain func(string) string) (ClonePlan, error) {
	// ref: 54030e094f16
	plan := ClonePlan{Services: []CloneName{}, Volumes: []CloneName{}, Domains: []CloneName{}}
	f, err := Parse(body)
	if err != nil {
		return plan, err
	}
	if _, err := f.ApplyProfiles(profiles); err != nil {
		return plan, err
	}
	plan.GeneratedSecrets = magicVarPattern.Match(body)
	keys := sortedServiceNames(f)
	shared, _ := sharedNamedVolumes(f, keys)
	seen := map[string]bool{}
	for _, key := range keys {
		svc := f.Services[key]
		plan.Services = append(plan.Services, CloneName{Service: key, From: from + "-" + key, To: to + "-" + key})
		if svc.Build != nil {
			plan.Blockers = append(plan.Blockers, fmt.Sprintf("service %q is built from source, which a clone cannot copy", key))
		}
		for _, v := range svc.Volumes {
			if v.HostPath != "" {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("service %q mounts host path %s, which both stacks would share", key, v.HostPath))
				continue
			}
			owner := key
			if o, ok := shared[v.Name]; ok {
				owner = o
			}
			old := volumeName(from, owner, v.Name)
			if v.Name == "" || seen[old] {
				continue
			}
			seen[old] = true
			plan.Volumes = append(plan.Volumes, CloneName{Service: owner, From: old, To: volumeName(to, owner, v.Name)})
		}
	}
	for key, d := range f.Domains {
		if _, ok := f.Services[key]; ok {
			plan.Domains = append(plan.Domains, CloneName{Service: key, From: d, To: domain(d)})
		}
	}
	stripped, err := StripFixedNetworks(body)
	if err != nil {
		return plan, err
	}
	if !bytes.Equal(stripped, body) {
		plan.Warnings = append(plan.Warnings, "fixed subnets and addresses are not copied, the source stack holds them")
	}
	sort.Slice(plan.Domains, func(i, j int) bool { return plan.Domains[i].Service < plan.Domains[j].Service })
	slices.Sort(plan.Warnings)
	return plan, nil
}

// RewriteDomains replaces the x-levelrail-domains of body through domain, dropping entries that map to "".
func RewriteDomains(body []byte, domain func(string) string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("compose: parse: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return body, nil
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "x-levelrail-domains" || root.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		var kept []*yaml.Node
		for j, m := 0, root.Content[i+1].Content; j+1 < len(m); j += 2 {
			if next := domain(m[j+1].Value); next != "" {
				value := *m[j+1]
				value.Value = next
				kept = append(kept, m[j], &value)
			}
		}
		if len(kept) == 0 {
			root.Content = append(root.Content[:i], root.Content[i+2:]...)
		} else {
			root.Content[i+1].Content = kept
		}
		return encodeDocument(&doc)
	}
	return body, nil
}

func encodeDocument(doc *yaml.Node) ([]byte, error) {
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("compose: encode: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("compose: encode: %w", err)
	}
	return out.Bytes(), nil
}
