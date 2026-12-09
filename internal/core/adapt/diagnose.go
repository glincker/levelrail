// Package adapt converts domain types to the plain structs of the decider contract and back.
package adapt

import (
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/lognorm"
)

// DiagnoseInput converts a diagnosis input to the contract form.
func DiagnoseInput(in diagnose.Input) api.DiagnoseInput {
	// ref: 857ab371bf58
	out := api.DiagnoseInput{ResourceID: in.ServiceName, Observed: factsToAPI(in.Facts)}
	for _, l := range in.RecentLogLines {
		out.LogTail = append(out.LogTail, lognorm.Scrub(l))
	}
	if in.Attempt != nil {
		out.Attempt = &api.DiagAttempt{Status: in.Attempt.Status, Error: lognorm.Scrub(in.Attempt.Error)}
	}
	for _, c := range in.Conditions {
		out.Conditions = append(out.Conditions, api.DiagCondition{Type: c.Type, Status: c.Status, Reason: c.Reason, Message: lognorm.Scrub(c.Message)})
	}
	if c := in.Crashloop; c != nil {
		out.Crashloop = &api.DiagCrashloop{Firing: c.Firing, RestartCount: c.RestartCount, RestartCountThreshold: c.RestartCountThreshold, RestartWindow: c.RestartWindow}
	}
	return out
}

// DiagnoseInputToDomain is the inverse of DiagnoseInput.
func DiagnoseInputToDomain(in api.DiagnoseInput) diagnose.Input {
	out := diagnose.Input{ServiceName: in.ResourceID, RecentLogLines: in.LogTail, Facts: factsToDomain(in.Observed)}
	if in.Attempt != nil {
		out.Attempt = &diagnose.AttemptInput{Status: in.Attempt.Status, Error: in.Attempt.Error}
	}
	for _, c := range in.Conditions {
		out.Conditions = append(out.Conditions, diagnose.ConditionInput{Type: c.Type, Status: c.Status, Reason: c.Reason, Message: c.Message})
	}
	if c := in.Crashloop; c != nil {
		out.Crashloop = &diagnose.CrashloopInput{Firing: c.Firing, RestartCount: c.RestartCount, RestartCountThreshold: c.RestartCountThreshold, RestartWindow: c.RestartWindow}
	}
	return out
}

// DiagnosisFromResult converts a rule-based result to the contract form.
func DiagnosisFromResult(res diagnose.Result) api.Diagnosis {
	out := api.Diagnosis{Explanation: res.Explanation, Suggestion: res.Suggestion, Confidence: res.Confidence, Signals: signalsToAPI(res.MatchedSignals)}
	for _, c := range res.Causes {
		ac := api.DiagCause{Code: c.Code, Title: c.Title, Explanation: c.Explanation, Confidence: c.Confidence, Evidence: signalsToAPI(c.Evidence)}
		for _, f := range c.Fixes {
			af := api.DiagFix{N: f.N, Label: f.Label, Kind: f.Kind, Hint: f.Hint, Redeploy: f.Redeploy}
			for _, ch := range f.Changes {
				af.Changes = append(af.Changes, api.DiagChange{Field: ch.Field, From: ch.From, To: ch.To, NeedsInput: ch.NeedsInput})
			}
			ac.Fixes = append(ac.Fixes, af)
		}
		out.CauseList = append(out.CauseList, ac)
		out.Causes = append(out.Causes, c.Code)
	}
	return out
}

// DiagnosisToResult converts a contract diagnosis back to the domain result.
func DiagnosisToResult(d api.Diagnosis) diagnose.Result {
	out := diagnose.Result{Explanation: d.Explanation, Suggestion: d.Suggestion, Confidence: d.Confidence, MatchedSignals: signalsToDomain(d.Signals)}
	if out.Confidence == "" {
		out.Confidence = diagnose.ConfidenceNone
	}
	for _, c := range d.CauseList {
		dc := diagnose.Cause{Code: c.Code, Title: c.Title, Explanation: c.Explanation, Confidence: c.Confidence, Evidence: signalsToDomain(c.Evidence)}
		for _, f := range c.Fixes {
			df := diagnose.Fix{N: f.N, Label: f.Label, Kind: f.Kind, Hint: f.Hint, Redeploy: f.Redeploy}
			for _, ch := range f.Changes {
				df.Changes = append(df.Changes, diagnose.Change{Field: ch.Field, From: ch.From, To: ch.To, NeedsInput: ch.NeedsInput})
			}
			dc.Fixes = append(dc.Fixes, df)
		}
		out.Causes = append(out.Causes, dc)
	}
	return out
}

func signalsToAPI(in []diagnose.Signal) []api.DiagSignal {
	var out []api.DiagSignal
	for _, s := range in {
		out = append(out, api.DiagSignal{Source: s.Source, Excerpt: s.Excerpt})
	}
	return out
}

func signalsToDomain(in []api.DiagSignal) []diagnose.Signal {
	var out []diagnose.Signal
	for _, s := range in {
		out = append(out, diagnose.Signal{Source: s.Source, Excerpt: s.Excerpt})
	}
	return out
}

func factsToAPI(f diagnose.Facts) api.DiagFacts {
	return api.DiagFacts{Port: f.Port, HealthPath: f.HealthPath, MemoryBytes: f.MemoryBytes, OOMFactor: f.OOMFactor, HasExit: f.HasExit, ExitCode: f.ExitCode,
		OOMKilled: f.OOMKilled, NodeArch: f.NodeArch, ListeningPorts: f.ListeningPorts, ExposedPorts: f.ExposedPorts, EnvKeys: f.EnvKeys, BuildFailed: f.BuildFailed,
		BuildType: f.BuildType, BuildPath: f.BuildPath, DockerfileCandidates: f.DockerfileCandidates}
}

func factsToDomain(f api.DiagFacts) diagnose.Facts {
	return diagnose.Facts{Port: f.Port, HealthPath: f.HealthPath, MemoryBytes: f.MemoryBytes, OOMFactor: f.OOMFactor, HasExit: f.HasExit, ExitCode: f.ExitCode,
		OOMKilled: f.OOMKilled, NodeArch: f.NodeArch, ListeningPorts: f.ListeningPorts, ExposedPorts: f.ExposedPorts, EnvKeys: f.EnvKeys, BuildFailed: f.BuildFailed,
		BuildType: f.BuildType, BuildPath: f.BuildPath, DockerfileCandidates: f.DockerfileCandidates}
}
