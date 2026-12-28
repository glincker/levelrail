package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/syslogin"
)

// WithSyslogReceiver exposes the syslog listener's status.
func WithSyslogReceiver(s *syslogin.Server) Option {
	// ref: 006a14809e3b
	return func(rt *Router) { rt.syslog = s }
}

// SyslogConfig reads the syslog.* settings.
func SyslogConfig(s *runtimesettings.Service) func(context.Context) syslogin.Config {
	return func(ctx context.Context) syslogin.Config {
		return syslogin.Config{
			Enabled:   s.Bool(ctx, runtimesettings.KeySyslogEnabled),
			Listen:    s.String(ctx, runtimesettings.KeySyslogListen),
			Allowed:   syslogin.ParseAllowed(s.String(ctx, runtimesettings.KeySyslogSources)),
			PerSecond: s.Int(ctx, runtimesettings.KeySyslogPerSecond),
		}
	}
}

type syslogSenderResource struct {
	Address  string    `json:"address"`
	LastSeen time.Time `json:"last_seen"`
}

type syslogResource struct {
	Listening     string                 `json:"listening,omitempty"`
	Error         string                 `json:"error,omitempty"`
	Received      uint64                 `json:"received"`
	DroppedSource uint64                 `json:"dropped_source"`
	DroppedRate   uint64                 `json:"dropped_rate"`
	Failed        uint64                 `json:"failed"`
	Senders       []syslogSenderResource `json:"senders"`
}

func (rt *Router) registerSyslogRoutes(mux *http.ServeMux) {
	// Listener state and the devices heard from; lines are read through log search with source=syslog.
	mux.HandleFunc("GET /api/v1/syslog", rt.requireAbility(AbilityRoot, rt.handleGetSyslog))
}

func (rt *Router) handleGetSyslog(w http.ResponseWriter, _ *http.Request) {
	res := syslogResource{Senders: []syslogSenderResource{}}
	if rt.syslog != nil {
		s := rt.syslog.Snapshot()
		res.Listening, res.Error, res.Received = s.Listening, s.Error, s.Received
		res.DroppedSource, res.DroppedRate, res.Failed = s.DroppedSource, s.DroppedRate, s.Failed
		for a, at := range s.Senders {
			res.Senders = append(res.Senders, syslogSenderResource{Address: a, LastSeen: at})
		}
		slices.SortFunc(res.Senders, func(a, b syslogSenderResource) int { return strings.Compare(a.Address, b.Address) })
	}
	writeJSON(w, http.StatusOK, res)
}
