package pipeline

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// UnmarshalYAML decodes the `on` block. A trigger key with no value
// (`push:`) means "on, with defaults", which a plain pointer field would
// decode as off.
func (t *Triggers) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: on must be a mapping", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i].Value, n.Content[i+1]
		isNull := val.Kind == yaml.ScalarNode && val.Tag == "!!null"
		var err error
		switch key {
		case "push":
			t.Push = &RefTrigger{}
			err = decodeUnlessNull(val, isNull, t.Push)
		case "pull_request":
			t.PullRequest = &PRTrigger{}
			err = decodeUnlessNull(val, isNull, t.PullRequest)
		case "merge_group":
			t.MergeGroup = &MergeGroupTrigger{}
			err = decodeUnlessNull(val, isNull, t.MergeGroup)
		case "tag":
			t.Tag = &TagTrigger{}
			err = decodeUnlessNull(val, isNull, t.Tag)
		case "manual":
			t.Manual = &ManualTrigger{}
			err = decodeUnlessNull(val, isNull, t.Manual)
		case "pipeline":
			t.Pipeline = &UpstreamTrigger{}
			err = decodeUnlessNull(val, isNull, t.Pipeline)
		case "alert":
			t.Alert = &AlertTrigger{}
			err = decodeUnlessNull(val, isNull, t.Alert)
		case "cert_renewed":
			t.CertRenewed = &CertRenewedTrigger{}
			err = decodeUnlessNull(val, isNull, t.CertRenewed)
		case "schedule":
			err = val.Decode(&t.Schedule)
		case "api":
			err = decodeAPITrigger(val, &t.API)
		case "webhook":
			t.Webhook = &WebhookTrigger{}
			err = decodeUnlessNull(val, isNull, t.Webhook)
		default:
			err = fmt.Errorf("line %d: unknown trigger %q", n.Content[i].Line, key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func decodeUnlessNull(val *yaml.Node, isNull bool, out any) error {
	if isNull {
		return nil
	}
	return val.Decode(out)
}

// IsEmpty reports whether no trigger is configured.
func (t Triggers) IsEmpty() bool {
	return t.Push == nil && t.PullRequest == nil && t.Tag == nil && t.MergeGroup == nil && t.Manual == nil && len(t.Schedule) == 0 && !t.API && t.Webhook == nil && t.Pipeline == nil && t.Alert == nil && t.CertRenewed == nil
}

// decodeAPITrigger accepts api: true and api: {} (an empty map means enabled,
// like the other triggers) and rejects a non-empty map with a clear message.
func decodeAPITrigger(val *yaml.Node, out *bool) error {
	if val.Kind == yaml.MappingNode {
		if len(val.Content) > 0 {
			return fmt.Errorf("line %d: on.api takes true or {} and has no options", val.Line)
		}
		*out = true
		return nil
	}
	return val.Decode(out)
}
