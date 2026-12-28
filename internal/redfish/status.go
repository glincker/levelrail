package redfish

import (
	"context"
	"fmt"
	"net/http"
	"slices"
)

// Sensor is one temperature or fan reading.
type Sensor struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Reading *float64 `json:"reading,omitempty"`
	Health  string   `json:"health,omitempty"`
}

// Event is one BMC log line.
type Event struct {
	Created  string `json:"created"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// Status is what the BMC reports. Sensors and events stay empty when the BMC has none.
type Status struct {
	Model   string   `json:"model"`
	Power   string   `json:"power"`
	Health  string   `json:"health"`
	Sensors []Sensor `json:"sensors"`
	Events  []Event  `json:"events"`
}

type health struct {
	Health string `json:"Health"`
}

type system struct {
	Model       string `json:"Model"`
	PowerState  string `json:"PowerState"`
	Status      health `json:"Status"`
	LogServices link   `json:"LogServices"`
	Actions     struct {
		Reset struct {
			Target string   `json:"target"`
			Types  []string `json:"ResetType@Redfish.AllowableValues"`
		} `json:"#ComputerSystem.Reset"`
	} `json:"Actions"`
}

func (c *Client) system(ctx context.Context) (system, error) {
	// ref: 314f4fcdc580
	var s system
	path, err := c.first(ctx, "/redfish/v1/Systems")
	if err != nil {
		return s, err
	}
	return s, c.do(ctx, http.MethodGet, path, nil, &s)
}

// Read returns power state, sensors and the newest events.
func (c *Client) Read(ctx context.Context, events int) (Status, error) {
	s, err := c.system(ctx)
	if err != nil {
		return Status{}, err
	}
	return Status{Model: s.Model, Power: s.PowerState, Health: s.Status.Health,
		Sensors: c.sensors(ctx), Events: c.events(ctx, s.LogServices.ID, events)}, nil
}

// sensors is best effort: many controllers omit the Thermal resource.
func (c *Client) sensors(ctx context.Context) []Sensor {
	out := []Sensor{}
	chassis, err := c.first(ctx, "/redfish/v1/Chassis")
	if err != nil {
		return out
	}
	var th struct {
		Temperatures []struct {
			Name    string   `json:"Name"`
			Celsius *float64 `json:"ReadingCelsius"`
			Status  health   `json:"Status"`
		} `json:"Temperatures"`
		Fans []struct {
			Name    string   `json:"Name"`
			Reading *float64 `json:"Reading"`
			Status  health   `json:"Status"`
		} `json:"Fans"`
	}
	if c.do(ctx, http.MethodGet, chassis+"/Thermal", nil, &th) != nil {
		return out
	}
	for _, t := range th.Temperatures {
		out = append(out, Sensor{Name: t.Name, Kind: "temperature", Reading: t.Celsius, Health: t.Status.Health})
	}
	for _, f := range th.Fans {
		out = append(out, Sensor{Name: f.Name, Kind: "fan", Reading: f.Reading, Health: f.Status.Health})
	}
	return out
}

// events is best effort: log services differ a lot between vendors.
func (c *Client) events(ctx context.Context, services string, limit int) []Event {
	out := []Event{}
	service, err := c.first(ctx, services)
	if err != nil {
		return out
	}
	var page struct {
		Members []struct {
			Created  string `json:"Created"`
			Severity string `json:"Severity"`
			Message  string `json:"Message"`
		} `json:"Members"`
	}
	if c.do(ctx, http.MethodGet, service+"/Entries", nil, &page) != nil {
		return out
	}
	for _, e := range page.Members {
		out = append(out, Event{Created: e.Created, Severity: e.Severity, Message: e.Message})
	}
	// ISO 8601 times sort as text; newest first.
	slices.SortStableFunc(out, func(a, b Event) int {
		switch {
		case a.Created > b.Created:
			return -1
		case a.Created < b.Created:
			return 1
		}
		return 0
	})
	return out[:min(len(out), limit)]
}

// Power actions.
const (
	ActionOn    = "on"
	ActionCycle = "cycle"
)

// resetTypes are tried in order; a controller lists the ones it accepts.
var resetTypes = map[string][]string{
	ActionOn:    {"On", "ForceOn"},
	ActionCycle: {"PowerCycle", "ForceRestart"},
}

// Power turns the server on or power cycles it.
func (c *Client) Power(ctx context.Context, action string) error {
	want, ok := resetTypes[action]
	if !ok {
		return fmt.Errorf("%w: action must be on or cycle", ErrInvalid)
	}
	s, err := c.system(ctx)
	if err != nil {
		return err
	}
	reset := s.Actions.Reset
	for _, t := range want {
		if len(reset.Types) == 0 || slices.Contains(reset.Types, t) {
			return c.do(ctx, http.MethodPost, reset.Target, map[string]string{"ResetType": t}, nil)
		}
	}
	return ErrUnsupported
}
