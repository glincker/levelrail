package mqttpub

import (
	"encoding/json"
	"strings"
	"time"
)

// Kinds of entity, also the middle topic segment.
const (
	KindServer = "server"
	KindApp    = "app"
	KindBackup = "backup"
	KindUPS    = "ups"
)

// Entity is one Home Assistant sensor. Binary entities take ON or OFF.
type Entity struct {
	Kind, ID, Name, State string
	Binary                bool
	// Class is the Home Assistant device_class, may be empty.
	Class string
	Unit  string
}

// Options name the topics.
type Options struct {
	Discovery   string
	Prefix      string
	Device      string
	ExpireAfter time.Duration
}

// Slug keeps a name safe inside a topic and a unique id.
func Slug(s string) string {
	// ref: 17ef87738ed5
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return '_'
	}, s)
}

// Messages builds the discovery config and the state publish of every entity.
func Messages(o Options, entities []Entity) []Message {
	out := make([]Message, 0, 2*len(entities))
	device := Slug(o.Device)
	for _, e := range entities {
		id := Slug(e.Kind + "_" + e.ID)
		state := strings.Trim(o.Prefix, "/") + "/" + e.Kind + "/" + Slug(e.ID) + "/state"
		component := "sensor"
		if e.Binary {
			component = "binary_sensor"
		}
		cfg := map[string]any{
			"name":        e.Name,
			"unique_id":   device + "_" + id,
			"state_topic": state,
			"device":      map[string]any{"identifiers": []string{device}, "name": o.Device},
		}
		if e.Class != "" {
			cfg["device_class"] = e.Class
		}
		if e.Unit != "" {
			cfg["unit_of_measurement"] = e.Unit
		}
		if o.ExpireAfter > 0 {
			cfg["expire_after"] = int(o.ExpireAfter / time.Second)
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			continue
		}
		out = append(out,
			Message{Topic: strings.Trim(o.Discovery, "/") + "/" + component + "/" + device + "/" + id + "/config", Payload: string(raw)},
			Message{Topic: state, Payload: e.State})
	}
	return out
}
