package instantundo

import "github.com/glincker/levelrail/internal/dbschema"

// App is what the decision needs to know about the service and its node.
type App struct {
	CanPause bool
	// Spread is true when replicas run on more than one node.
	Spread bool
	// Stopped covers suspended and napping apps.
	Stopped bool
	// Routed is false for workers, which would resume old jobs when thawed.
	Routed          bool
	Cron            bool
	RunToCompletion bool
	// FixedHostPorts covers a pinned host port, published ports and stream ports.
	FixedHostPorts bool
	// WritableVolumes counts named volumes and bind mounts the app can write to.
	WritableVolumes int
	// StopFirst is true when a deploy stops the old release before the new one starts.
	StopFirst        bool
	SidecarsOrEgress bool
}

// Data is what is known about the schema since the old release was serving.
type Data struct {
	// SchemaVerdict is a dbschema verdict; empty counts as unknown.
	SchemaVerdict string
	// SchemaChecked is true when at least one database of the app was actually read.
	SchemaChecked bool
	PreDeployHook bool
}

func appRefusals(a App) []Refusal {
	// ref: c60a080026be
	var out []Refusal
	add := func(bad bool, code Code, msg string) {
		if bad {
			out = append(out, Refusal{code, msg})
		}
	}
	add(!a.CanPause, CodeCannotPause, "this node cannot pause containers")
	add(a.Spread, CodeSpread, "replicas are spread across nodes")
	add(a.Stopped, CodeStopped, "the app is stopped or asleep")
	add(!a.Routed || a.Cron || a.RunToCompletion, CodeWorker, "workers and jobs are never parked")
	add(a.FixedHostPorts, CodeHostPorts, "the app holds fixed host ports")
	add(a.WritableVolumes > 0, CodeVolumes, "the app writes to volumes")
	add(a.StopFirst, CodeStopFirst, "deploys stop the old release first")
	add(a.SidecarsOrEgress, CodeSidecars, "the app has sidecars or an egress policy")
	return out
}

// dataRefusals fails closed when strict: a thaw needs proof, parking only
// refuses what is already known to be unusable.
func dataRefusals(d Data, strict bool) []Refusal {
	switch d.SchemaVerdict {
	case dbschema.VerdictBreaking:
		return []Refusal{{CodeSchemaBreaking, "the database schema has moved past the old release"}}
	case dbschema.VerdictNone, dbschema.VerdictAdditive:
	default:
		if strict {
			return []Refusal{{CodeSchemaUnknown, "the database schema could not be checked"}}
		}
	}
	if strict && d.PreDeployHook && !d.SchemaChecked {
		return []Refusal{{CodeMigration, "a pre-deploy command ran and no database could be checked"}}
	}
	return nil
}
