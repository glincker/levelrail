// Package wire converts the decision engine's plain structs to and from the coreapi messages.
package wire

import (
	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
)

func mapSlice[S, D any](in []S, f func(S) D) []D {
	// ref: 75e020d88c75
	// ref: ce8bea0da9e9
	if in == nil {
		return nil
	}
	out := make([]D, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

func toInt64s(in []int) []int64 {
	return mapSlice(in, func(v int) int64 { return int64(v) })
}

func fromInt64s(in []int64) []int {
	return mapSlice(in, func(v int64) int { return int(v) })
}

func toInt64Ptr(v *int) *int64 {
	if v == nil {
		return nil
	}
	n := int64(*v)
	return &n
}

func fromInt64Ptr(v *int64) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

// ToNodeSnapshot maps the plain struct to its message.
func ToNodeSnapshot(x api.NodeSnapshot) *corev1.NodeSnapshot {
	return &corev1.NodeSnapshot{
		NodeId:     x.NodeID,
		Healthy:    x.Healthy,
		PriorState: x.PriorState,
		Resources:  x.Resources,
	}
}

// FromNodeSnapshot maps the message back; a nil message gives the zero value.
func FromNodeSnapshot(p *corev1.NodeSnapshot) api.NodeSnapshot {
	if p == nil {
		return api.NodeSnapshot{}
	}
	return api.NodeSnapshot{
		NodeID:     p.NodeId,
		Healthy:    p.Healthy,
		PriorState: p.PriorState,
		Resources:  p.Resources,
	}
}

// ToDrainRequest maps the plain struct to its message.
func ToDrainRequest(x api.DrainRequest) *corev1.DrainRequest {
	return &corev1.DrainRequest{
		NodeId:    x.NodeID,
		Resources: x.Resources,
		Items:     mapSlice(x.Items, ToDrainItem),
	}
}

// FromDrainRequest maps the message back; a nil message gives the zero value.
func FromDrainRequest(p *corev1.DrainRequest) api.DrainRequest {
	if p == nil {
		return api.DrainRequest{}
	}
	return api.DrainRequest{
		NodeID:    p.NodeId,
		Resources: p.Resources,
		Items:     mapSlice(p.Items, FromDrainItem),
	}
}

// ToDrainPlan maps the plain struct to its message.
func ToDrainPlan(x api.DrainPlan) *corev1.DrainPlan {
	return &corev1.DrainPlan{
		Order:   x.Order,
		Reasons: x.Reasons,
		Steps:   mapSlice(x.Steps, ToDrainStep),
	}
}

// FromDrainPlan maps the message back; a nil message gives the zero value.
func FromDrainPlan(p *corev1.DrainPlan) api.DrainPlan {
	if p == nil {
		return api.DrainPlan{}
	}
	return api.DrainPlan{
		Order:   p.Order,
		Reasons: p.Reasons,
		Steps:   mapSlice(p.Steps, FromDrainStep),
	}
}

// ToScaleInRequest maps the plain struct to its message.
func ToScaleInRequest(x api.ScaleInRequest) *corev1.ScaleInRequest {
	return &corev1.ScaleInRequest{
		Nodes:            mapSlice(x.Nodes, ToNodeSnapshot),
		IdleThresholdMin: int64(x.IdleThresholdMin),
		Facts:            mapSlice(x.Facts, ToScaleInNode),
	}
}

// FromScaleInRequest maps the message back; a nil message gives the zero value.
func FromScaleInRequest(p *corev1.ScaleInRequest) api.ScaleInRequest {
	if p == nil {
		return api.ScaleInRequest{}
	}
	return api.ScaleInRequest{
		Nodes:            mapSlice(p.Nodes, FromNodeSnapshot),
		IdleThresholdMin: int(p.IdleThresholdMin),
		Facts:            mapSlice(p.Facts, FromScaleInNode),
	}
}

// ToScaleInPlan maps the plain struct to its message.
func ToScaleInPlan(x api.ScaleInPlan) *corev1.ScaleInPlan {
	return &corev1.ScaleInPlan{
		RemoveNodeIds: x.RemoveNodeIDs,
		Reasons:       x.Reasons,
		Candidates:    mapSlice(x.Candidates, ToScaleInCandidate),
	}
}

// FromScaleInPlan maps the message back; a nil message gives the zero value.
func FromScaleInPlan(p *corev1.ScaleInPlan) api.ScaleInPlan {
	if p == nil {
		return api.ScaleInPlan{}
	}
	return api.ScaleInPlan{
		RemoveNodeIDs: p.RemoveNodeIds,
		Reasons:       p.Reasons,
		Candidates:    mapSlice(p.Candidates, FromScaleInCandidate),
	}
}

// ToMeshSnapshot maps the plain struct to its message.
func ToMeshSnapshot(x api.MeshSnapshot) *corev1.MeshSnapshot {
	return &corev1.MeshSnapshot{
		Nodes: mapSlice(x.Nodes, ToNodeSnapshot),
	}
}

// FromMeshSnapshot maps the message back; a nil message gives the zero value.
func FromMeshSnapshot(p *corev1.MeshSnapshot) api.MeshSnapshot {
	if p == nil {
		return api.MeshSnapshot{}
	}
	return api.MeshSnapshot{
		Nodes: mapSlice(p.Nodes, FromNodeSnapshot),
	}
}

// ToMeshPath maps the plain struct to its message.
func ToMeshPath(x api.MeshPath) *corev1.MeshPath {
	return &corev1.MeshPath{
		From: x.From,
		To:   x.To,
		Via:  x.Via,
	}
}

// FromMeshPath maps the message back; a nil message gives the zero value.
func FromMeshPath(p *corev1.MeshPath) api.MeshPath {
	if p == nil {
		return api.MeshPath{}
	}
	return api.MeshPath{
		From: p.From,
		To:   p.To,
		Via:  p.Via,
	}
}

// ToMeshPlan maps the plain struct to its message.
func ToMeshPlan(x api.MeshPlan) *corev1.MeshPlan {
	return &corev1.MeshPlan{
		Paths: mapSlice(x.Paths, ToMeshPath),
	}
}

// FromMeshPlan maps the message back; a nil message gives the zero value.
func FromMeshPlan(p *corev1.MeshPlan) api.MeshPlan {
	if p == nil {
		return api.MeshPlan{}
	}
	return api.MeshPlan{
		Paths: mapSlice(p.Paths, FromMeshPath),
	}
}

// ToDiagnoseInput maps the plain struct to its message.
func ToDiagnoseInput(x api.DiagnoseInput) *corev1.DiagnoseInput {
	return &corev1.DiagnoseInput{
		ResourceId: x.ResourceID,
		LogTail:    x.LogTail,
		Attempt:    ptrToDiagAttempt(x.Attempt),
		Conditions: mapSlice(x.Conditions, ToDiagCondition),
		Crashloop:  ptrToDiagCrashloop(x.Crashloop),
		Observed:   ToDiagFacts(x.Observed),
	}
}

// FromDiagnoseInput maps the message back; a nil message gives the zero value.
func FromDiagnoseInput(p *corev1.DiagnoseInput) api.DiagnoseInput {
	if p == nil {
		return api.DiagnoseInput{}
	}
	return api.DiagnoseInput{
		ResourceID: p.ResourceId,
		LogTail:    p.LogTail,
		Attempt:    ptrFromDiagAttempt(p.Attempt),
		Conditions: mapSlice(p.Conditions, FromDiagCondition),
		Crashloop:  ptrFromDiagCrashloop(p.Crashloop),
		Observed:   FromDiagFacts(p.Observed),
	}
}

// ToDiagAttempt maps the plain struct to its message.
func ToDiagAttempt(x api.DiagAttempt) *corev1.DiagAttempt {
	return &corev1.DiagAttempt{
		Status: x.Status,
		Error:  x.Error,
	}
}

// FromDiagAttempt maps the message back; a nil message gives the zero value.
func FromDiagAttempt(p *corev1.DiagAttempt) api.DiagAttempt {
	if p == nil {
		return api.DiagAttempt{}
	}
	return api.DiagAttempt{
		Status: p.Status,
		Error:  p.Error,
	}
}

// ToDiagCondition maps the plain struct to its message.
func ToDiagCondition(x api.DiagCondition) *corev1.DiagCondition {
	return &corev1.DiagCondition{
		Type:    x.Type,
		Status:  x.Status,
		Reason:  x.Reason,
		Message: x.Message,
	}
}

// FromDiagCondition maps the message back; a nil message gives the zero value.
func FromDiagCondition(p *corev1.DiagCondition) api.DiagCondition {
	if p == nil {
		return api.DiagCondition{}
	}
	return api.DiagCondition{
		Type:    p.Type,
		Status:  p.Status,
		Reason:  p.Reason,
		Message: p.Message,
	}
}

// ToDiagCrashloop maps the plain struct to its message.
func ToDiagCrashloop(x api.DiagCrashloop) *corev1.DiagCrashloop {
	return &corev1.DiagCrashloop{
		Firing:                x.Firing,
		RestartCount:          int64(x.RestartCount),
		RestartCountThreshold: int64(x.RestartCountThreshold),
		RestartWindow:         x.RestartWindow,
	}
}

// FromDiagCrashloop maps the message back; a nil message gives the zero value.
func FromDiagCrashloop(p *corev1.DiagCrashloop) api.DiagCrashloop {
	if p == nil {
		return api.DiagCrashloop{}
	}
	return api.DiagCrashloop{
		Firing:                p.Firing,
		RestartCount:          int(p.RestartCount),
		RestartCountThreshold: int(p.RestartCountThreshold),
		RestartWindow:         p.RestartWindow,
	}
}

// ToDiagFacts maps the plain struct to its message.
func ToDiagFacts(x api.DiagFacts) *corev1.DiagFacts {
	return &corev1.DiagFacts{
		Port:                 int64(x.Port),
		HealthPath:           x.HealthPath,
		MemoryBytes:          x.MemoryBytes,
		OomFactor:            x.OOMFactor,
		HasExit:              x.HasExit,
		ExitCode:             int64(x.ExitCode),
		OomKilled:            x.OOMKilled,
		NodeArch:             x.NodeArch,
		ListeningPorts:       toInt64s(x.ListeningPorts),
		ExposedPorts:         toInt64s(x.ExposedPorts),
		EnvKeys:              x.EnvKeys,
		BuildFailed:          x.BuildFailed,
		BuildType:            x.BuildType,
		BuildPath:            x.BuildPath,
		DockerfileCandidates: x.DockerfileCandidates,
	}
}

// FromDiagFacts maps the message back; a nil message gives the zero value.
func FromDiagFacts(p *corev1.DiagFacts) api.DiagFacts {
	if p == nil {
		return api.DiagFacts{}
	}
	return api.DiagFacts{
		Port:                 int(p.Port),
		HealthPath:           p.HealthPath,
		MemoryBytes:          p.MemoryBytes,
		OOMFactor:            p.OomFactor,
		HasExit:              p.HasExit,
		ExitCode:             int(p.ExitCode),
		OOMKilled:            p.OomKilled,
		NodeArch:             p.NodeArch,
		ListeningPorts:       fromInt64s(p.ListeningPorts),
		ExposedPorts:         fromInt64s(p.ExposedPorts),
		EnvKeys:              p.EnvKeys,
		BuildFailed:          p.BuildFailed,
		BuildType:            p.BuildType,
		BuildPath:            p.BuildPath,
		DockerfileCandidates: p.DockerfileCandidates,
	}
}

// ToDiagSignal maps the plain struct to its message.
func ToDiagSignal(x api.DiagSignal) *corev1.DiagSignal {
	return &corev1.DiagSignal{
		Source:  x.Source,
		Excerpt: x.Excerpt,
	}
}

// FromDiagSignal maps the message back; a nil message gives the zero value.
func FromDiagSignal(p *corev1.DiagSignal) api.DiagSignal {
	if p == nil {
		return api.DiagSignal{}
	}
	return api.DiagSignal{
		Source:  p.Source,
		Excerpt: p.Excerpt,
	}
}

// ToDiagChange maps the plain struct to its message.
func ToDiagChange(x api.DiagChange) *corev1.DiagChange {
	return &corev1.DiagChange{
		Field:      x.Field,
		From:       x.From,
		To:         x.To,
		NeedsInput: x.NeedsInput,
	}
}

// FromDiagChange maps the message back; a nil message gives the zero value.
func FromDiagChange(p *corev1.DiagChange) api.DiagChange {
	if p == nil {
		return api.DiagChange{}
	}
	return api.DiagChange{
		Field:      p.Field,
		From:       p.From,
		To:         p.To,
		NeedsInput: p.NeedsInput,
	}
}

// ToDiagFix maps the plain struct to its message.
func ToDiagFix(x api.DiagFix) *corev1.DiagFix {
	return &corev1.DiagFix{
		N:        int64(x.N),
		Label:    x.Label,
		Kind:     x.Kind,
		Changes:  mapSlice(x.Changes, ToDiagChange),
		Hint:     x.Hint,
		Redeploy: x.Redeploy,
	}
}

// FromDiagFix maps the message back; a nil message gives the zero value.
func FromDiagFix(p *corev1.DiagFix) api.DiagFix {
	if p == nil {
		return api.DiagFix{}
	}
	return api.DiagFix{
		N:        int(p.N),
		Label:    p.Label,
		Kind:     p.Kind,
		Changes:  mapSlice(p.Changes, FromDiagChange),
		Hint:     p.Hint,
		Redeploy: p.Redeploy,
	}
}

// ToDiagCause maps the plain struct to its message.
func ToDiagCause(x api.DiagCause) *corev1.DiagCause {
	return &corev1.DiagCause{
		Code:        x.Code,
		Title:       x.Title,
		Explanation: x.Explanation,
		Confidence:  x.Confidence,
		Evidence:    mapSlice(x.Evidence, ToDiagSignal),
		Fixes:       mapSlice(x.Fixes, ToDiagFix),
	}
}

// FromDiagCause maps the message back; a nil message gives the zero value.
func FromDiagCause(p *corev1.DiagCause) api.DiagCause {
	if p == nil {
		return api.DiagCause{}
	}
	return api.DiagCause{
		Code:        p.Code,
		Title:       p.Title,
		Explanation: p.Explanation,
		Confidence:  p.Confidence,
		Evidence:    mapSlice(p.Evidence, FromDiagSignal),
		Fixes:       mapSlice(p.Fixes, FromDiagFix),
	}
}

// ToDiagnosis maps the plain struct to its message.
func ToDiagnosis(x api.Diagnosis) *corev1.Diagnosis {
	return &corev1.Diagnosis{
		Causes:      x.Causes,
		Explanation: x.Explanation,
		Suggestion:  x.Suggestion,
		Confidence:  x.Confidence,
		Signals:     mapSlice(x.Signals, ToDiagSignal),
		CauseList:   mapSlice(x.CauseList, ToDiagCause),
	}
}

// FromDiagnosis maps the message back; a nil message gives the zero value.
func FromDiagnosis(p *corev1.Diagnosis) api.Diagnosis {
	if p == nil {
		return api.Diagnosis{}
	}
	return api.Diagnosis{
		Causes:      p.Causes,
		Explanation: p.Explanation,
		Suggestion:  p.Suggestion,
		Confidence:  p.Confidence,
		Signals:     mapSlice(p.Signals, FromDiagSignal),
		CauseList:   mapSlice(p.CauseList, FromDiagCause),
	}
}

// ToPairRequest maps the plain struct to its message.
func ToPairRequest(x api.PairRequest) *corev1.PairRequest {
	return &corev1.PairRequest{
		DeviceName: x.DeviceName,
		Abilities:  x.Abilities,
		Platform:   x.Platform,
		TtlSecs:    x.TTLSecs,
	}
}

// FromPairRequest maps the message back; a nil message gives the zero value.
func FromPairRequest(p *corev1.PairRequest) api.PairRequest {
	if p == nil {
		return api.PairRequest{}
	}
	return api.PairRequest{
		DeviceName: p.DeviceName,
		Abilities:  p.Abilities,
		Platform:   p.Platform,
		TTLSecs:    p.TtlSecs,
	}
}

// ToPairDecision maps the plain struct to its message.
func ToPairDecision(x api.PairDecision) *corev1.PairDecision {
	return &corev1.PairDecision{
		Allowed:   x.Allowed,
		Abilities: x.Abilities,
		TtlSecs:   x.TTLSecs,
		StepUp:    x.StepUp,
		Reason:    x.Reason,
	}
}

// FromPairDecision maps the message back; a nil message gives the zero value.
func FromPairDecision(p *corev1.PairDecision) api.PairDecision {
	if p == nil {
		return api.PairDecision{}
	}
	return api.PairDecision{
		Allowed:   p.Allowed,
		Abilities: p.Abilities,
		TTLSecs:   p.TtlSecs,
		StepUp:    p.StepUp,
		Reason:    p.Reason,
	}
}

// ToSessionFacts maps the plain struct to its message.
func ToSessionFacts(x api.SessionFacts) *corev1.SessionFacts {
	return &corev1.SessionFacts{
		DeviceId:  x.DeviceID,
		AgeSecs:   x.AgeSecs,
		Anomalies: x.Anomalies,
	}
}

// FromSessionFacts maps the message back; a nil message gives the zero value.
func FromSessionFacts(p *corev1.SessionFacts) api.SessionFacts {
	if p == nil {
		return api.SessionFacts{}
	}
	return api.SessionFacts{
		DeviceID:  p.DeviceId,
		AgeSecs:   p.AgeSecs,
		Anomalies: p.Anomalies,
	}
}

// ToSessionDecision maps the plain struct to its message.
func ToSessionDecision(x api.SessionDecision) *corev1.SessionDecision {
	return &corev1.SessionDecision{
		Refresh: x.Refresh,
		Revoke:  x.Revoke,
		Review:  x.Review,
		Reason:  x.Reason,
	}
}

// FromSessionDecision maps the message back; a nil message gives the zero value.
func FromSessionDecision(p *corev1.SessionDecision) api.SessionDecision {
	if p == nil {
		return api.SessionDecision{}
	}
	return api.SessionDecision{
		Refresh: p.Refresh,
		Revoke:  p.Revoke,
		Review:  p.Review,
		Reason:  p.Reason,
	}
}

// ToEnrollFacts maps the plain struct to its message.
func ToEnrollFacts(x api.EnrollFacts) *corev1.EnrollFacts {
	return &corev1.EnrollFacts{
		Kind:        x.Kind,
		Fingerprint: x.Fingerprint,
		Labels:      x.Labels,
		NodeName:    x.NodeName,
	}
}

// FromEnrollFacts maps the message back; a nil message gives the zero value.
func FromEnrollFacts(p *corev1.EnrollFacts) api.EnrollFacts {
	if p == nil {
		return api.EnrollFacts{}
	}
	return api.EnrollFacts{
		Kind:        p.Kind,
		Fingerprint: p.Fingerprint,
		Labels:      p.Labels,
		NodeName:    p.NodeName,
	}
}

// ToTrustVerdict maps the plain struct to its message.
func ToTrustVerdict(x api.TrustVerdict) *corev1.TrustVerdict {
	return &corev1.TrustVerdict{
		Outcome: x.Outcome,
		Reason:  x.Reason,
	}
}

// FromTrustVerdict maps the message back; a nil message gives the zero value.
func FromTrustVerdict(p *corev1.TrustVerdict) api.TrustVerdict {
	if p == nil {
		return api.TrustVerdict{}
	}
	return api.TrustVerdict{
		Outcome: p.Outcome,
		Reason:  p.Reason,
	}
}

// ToNodeFacts maps the plain struct to its message.
func ToNodeFacts(x api.NodeFacts) *corev1.NodeFacts {
	return &corev1.NodeFacts{
		NodeId:            x.NodeID,
		Os:                x.OS,
		SilentNanos:       x.SilentNanos,
		Seen:              x.Seen,
		Mode:              x.Mode,
		GraceNanos:        x.GraceNanos,
		Phase:             x.Phase,
		HasState:          x.HasState,
		RecoveringNanos:   x.RecoveringNanos,
		RecoveryHoldNanos: x.RecoveryHoldNanos,
		AllFenced:         x.AllFenced,
	}
}

// FromNodeFacts maps the message back; a nil message gives the zero value.
func FromNodeFacts(p *corev1.NodeFacts) api.NodeFacts {
	if p == nil {
		return api.NodeFacts{}
	}
	return api.NodeFacts{
		NodeID:            p.NodeId,
		OS:                p.Os,
		SilentNanos:       p.SilentNanos,
		Seen:              p.Seen,
		Mode:              p.Mode,
		GraceNanos:        p.GraceNanos,
		Phase:             p.Phase,
		HasState:          p.HasState,
		RecoveringNanos:   p.RecoveringNanos,
		RecoveryHoldNanos: p.RecoveryHoldNanos,
		AllFenced:         p.AllFenced,
	}
}

// ToNodeVerdict maps the plain struct to its message.
func ToNodeVerdict(x api.NodeVerdict) *corev1.NodeVerdict {
	return &corev1.NodeVerdict{
		Phase:  x.Phase,
		Act:    x.Act,
		Clear:  x.Clear,
		Reason: x.Reason,
	}
}

// FromNodeVerdict maps the message back; a nil message gives the zero value.
func FromNodeVerdict(p *corev1.NodeVerdict) api.NodeVerdict {
	if p == nil {
		return api.NodeVerdict{}
	}
	return api.NodeVerdict{
		Phase:  p.Phase,
		Act:    p.Act,
		Clear:  p.Clear,
		Reason: p.Reason,
	}
}

// ToEvacResource maps the plain struct to its message.
func ToEvacResource(x api.EvacResource) *corev1.EvacResource {
	return &corev1.EvacResource{
		Kind:     x.Kind,
		Name:     x.Name,
		Volumes:  x.Volumes,
		Priority: int32(x.Priority),
		Needs:    ToPlaceResources(x.Needs),
	}
}

// FromEvacResource maps the message back; a nil message gives the zero value.
func FromEvacResource(p *corev1.EvacResource) api.EvacResource {
	if p == nil {
		return api.EvacResource{}
	}
	return api.EvacResource{
		Kind:     p.Kind,
		Name:     p.Name,
		Volumes:  p.Volumes,
		Priority: int(p.Priority),
		Needs:    FromPlaceResources(p.Needs),
	}
}

// ToEvacRequest maps the plain struct to its message.
func ToEvacRequest(x api.EvacRequest) *corev1.EvacRequest {
	return &corev1.EvacRequest{
		NodeId:    x.NodeID,
		Resources: mapSlice(x.Resources, ToEvacResource),
		Targets:   mapSlice(x.Targets, ToCandidate),
		Policy:    ToPlacePolicy(x.Policy),
	}
}

// FromEvacRequest maps the message back; a nil message gives the zero value.
func FromEvacRequest(p *corev1.EvacRequest) api.EvacRequest {
	if p == nil {
		return api.EvacRequest{}
	}
	return api.EvacRequest{
		NodeID:    p.NodeId,
		Resources: mapSlice(p.Resources, FromEvacResource),
		Targets:   mapSlice(p.Targets, FromCandidate),
		Policy:    FromPlacePolicy(p.Policy),
	}
}

// ToEvacStep maps the plain struct to its message.
func ToEvacStep(x api.EvacStep) *corev1.EvacStep {
	return &corev1.EvacStep{
		Kind:   x.Kind,
		Name:   x.Name,
		Class:  x.Class,
		Reason: x.Reason,
	}
}

// FromEvacStep maps the message back; a nil message gives the zero value.
func FromEvacStep(p *corev1.EvacStep) api.EvacStep {
	if p == nil {
		return api.EvacStep{}
	}
	return api.EvacStep{
		Kind:   p.Kind,
		Name:   p.Name,
		Class:  p.Class,
		Reason: p.Reason,
	}
}

// ToEvacPlan maps the plain struct to its message.
func ToEvacPlan(x api.EvacPlan) *corev1.EvacPlan {
	return &corev1.EvacPlan{
		Steps: mapSlice(x.Steps, ToEvacStep),
	}
}

// FromEvacPlan maps the message back; a nil message gives the zero value.
func FromEvacPlan(p *corev1.EvacPlan) api.EvacPlan {
	if p == nil {
		return api.EvacPlan{}
	}
	return api.EvacPlan{
		Steps: mapSlice(p.Steps, FromEvacStep),
	}
}

// ToDrainItem maps the plain struct to its message.
func ToDrainItem(x api.DrainItem) *corev1.DrainItem {
	return &corev1.DrainItem{
		Kind:  x.Kind,
		Name:  x.Name,
		Place: ToPlaceRequest(x.Place),
	}
}

// FromDrainItem maps the message back; a nil message gives the zero value.
func FromDrainItem(p *corev1.DrainItem) api.DrainItem {
	if p == nil {
		return api.DrainItem{}
	}
	return api.DrainItem{
		Kind:  p.Kind,
		Name:  p.Name,
		Place: FromPlaceRequest(p.Place),
	}
}

// ToDrainStep maps the plain struct to its message.
func ToDrainStep(x api.DrainStep) *corev1.DrainStep {
	return &corev1.DrainStep{
		Kind:    x.Kind,
		Name:    x.Name,
		Target:  x.Target,
		Blocked: x.Blocked,
		Reason:  x.Reason,
		Pick:    ToPick(x.Pick),
	}
}

// FromDrainStep maps the message back; a nil message gives the zero value.
func FromDrainStep(p *corev1.DrainStep) api.DrainStep {
	if p == nil {
		return api.DrainStep{}
	}
	return api.DrainStep{
		Kind:    p.Kind,
		Name:    p.Name,
		Target:  p.Target,
		Blocked: p.Blocked,
		Reason:  p.Reason,
		Pick:    FromPick(p.Pick),
	}
}

// ToTargetRequest maps the plain struct to its message.
func ToTargetRequest(x api.TargetRequest) *corev1.TargetRequest {
	return &corev1.TargetRequest{
		Kind:          x.Kind,
		Name:          x.Name,
		From:          x.From,
		Place:         ToPlaceRequest(x.Place),
		DatabaseNodes: x.DatabaseNodes,
	}
}

// FromTargetRequest maps the message back; a nil message gives the zero value.
func FromTargetRequest(p *corev1.TargetRequest) api.TargetRequest {
	if p == nil {
		return api.TargetRequest{}
	}
	return api.TargetRequest{
		Kind:          p.Kind,
		Name:          p.Name,
		From:          p.From,
		Place:         FromPlaceRequest(p.Place),
		DatabaseNodes: p.DatabaseNodes,
	}
}

// ToTarget maps the plain struct to its message.
func ToTarget(x api.Target) *corev1.Target {
	return &corev1.Target{
		NodeId:   x.NodeID,
		Followed: x.Followed,
		Blocked:  x.Blocked,
		Reason:   x.Reason,
		Pick:     ToPick(x.Pick),
	}
}

// FromTarget maps the message back; a nil message gives the zero value.
func FromTarget(p *corev1.Target) api.Target {
	if p == nil {
		return api.Target{}
	}
	return api.Target{
		NodeID:   p.NodeId,
		Followed: p.Followed,
		Blocked:  p.Blocked,
		Reason:   p.Reason,
		Pick:     FromPick(p.Pick),
	}
}

// ToScaleInNode maps the plain struct to its message.
func ToScaleInNode(x api.ScaleInNode) *corev1.ScaleInNode {
	return &corev1.ScaleInNode{
		Id:           x.ID,
		Name:         x.Name,
		Pools:        x.Pools,
		IdleMin:      int64(x.IdleMin),
		Busy:         x.Busy,
		Provisioned:  x.Provisioned,
		ControlPlane: x.ControlPlane,
		HoldsVolumes: x.HoldsVolumes,
		AutoscaleOn:  x.AutoscaleOn,
		MonthlyPrice: x.MonthlyPrice,
	}
}

// FromScaleInNode maps the message back; a nil message gives the zero value.
func FromScaleInNode(p *corev1.ScaleInNode) api.ScaleInNode {
	if p == nil {
		return api.ScaleInNode{}
	}
	return api.ScaleInNode{
		ID:           p.Id,
		Name:         p.Name,
		Pools:        p.Pools,
		IdleMin:      int(p.IdleMin),
		Busy:         p.Busy,
		Provisioned:  p.Provisioned,
		ControlPlane: p.ControlPlane,
		HoldsVolumes: p.HoldsVolumes,
		AutoscaleOn:  p.AutoscaleOn,
		MonthlyPrice: p.MonthlyPrice,
	}
}

// ToScaleInCandidate maps the plain struct to its message.
func ToScaleInCandidate(x api.ScaleInCandidate) *corev1.ScaleInCandidate {
	return &corev1.ScaleInCandidate{
		NodeId: x.NodeID,
		Pool:   x.Pool,
		Reason: x.Reason,
	}
}

// FromScaleInCandidate maps the message back; a nil message gives the zero value.
func FromScaleInCandidate(p *corev1.ScaleInCandidate) api.ScaleInCandidate {
	if p == nil {
		return api.ScaleInCandidate{}
	}
	return api.ScaleInCandidate{
		NodeID: p.NodeId,
		Pool:   p.Pool,
		Reason: p.Reason,
	}
}

// ToCandidate maps the plain struct to its message.
func ToCandidate(x api.Candidate) *corev1.Candidate {
	return &corev1.Candidate{
		NodeId:      x.NodeID,
		Name:        x.Name,
		Labels:      x.Labels,
		Schedulable: x.Schedulable,
		Online:      x.Online,
		RelayOnly:   x.RelayOnly,
		Load:        int64(x.Load),
		Capacity:    ToPlaceCapacity(x.Capacity),
		Requested:   ToPlaceResources(x.Requested),
		Taints:      mapSlice(x.Taints, ToPlaceTaint),
		Workloads:   mapSlice(x.Workloads, ToLabelSet),
		Unreachable: x.Unreachable,
		Arch:        x.Arch,
	}
}

// FromCandidate maps the message back; a nil message gives the zero value.
func FromCandidate(p *corev1.Candidate) api.Candidate {
	if p == nil {
		return api.Candidate{}
	}
	return api.Candidate{
		NodeID:      p.NodeId,
		Name:        p.Name,
		Labels:      p.Labels,
		Schedulable: p.Schedulable,
		Online:      p.Online,
		RelayOnly:   p.RelayOnly,
		Load:        int(p.Load),
		Capacity:    FromPlaceCapacity(p.Capacity),
		Requested:   FromPlaceResources(p.Requested),
		Taints:      mapSlice(p.Taints, FromPlaceTaint),
		Workloads:   mapSlice(p.Workloads, FromLabelSet),
		Unreachable: p.Unreachable,
		Arch:        p.Arch,
	}
}

// ToLabelSet maps the plain struct to its message.
func ToLabelSet(x api.LabelSet) *corev1.LabelSet {
	return &corev1.LabelSet{
		Labels: x.Labels,
	}
}

// FromLabelSet maps the message back; a nil message gives the zero value.
func FromLabelSet(p *corev1.LabelSet) api.LabelSet {
	if p == nil {
		return api.LabelSet{}
	}
	return api.LabelSet{
		Labels: p.Labels,
	}
}

// ToPlaceAmount maps the plain struct to its message.
func ToPlaceAmount(x api.PlaceAmount) *corev1.PlaceAmount {
	return &corev1.PlaceAmount{
		Value: x.Value,
		Known: x.Known,
	}
}

// FromPlaceAmount maps the message back; a nil message gives the zero value.
func FromPlaceAmount(p *corev1.PlaceAmount) api.PlaceAmount {
	if p == nil {
		return api.PlaceAmount{}
	}
	return api.PlaceAmount{
		Value: p.Value,
		Known: p.Known,
	}
}

// ToPlaceCapacity maps the plain struct to its message.
func ToPlaceCapacity(x api.PlaceCapacity) *corev1.PlaceCapacity {
	return &corev1.PlaceCapacity{
		CpuMilli:       ToPlaceAmount(x.CPUMilli),
		MemoryBytes:    ToPlaceAmount(x.MemoryBytes),
		DiskTotalBytes: ToPlaceAmount(x.DiskTotalBytes),
		DiskFreeBytes:  ToPlaceAmount(x.DiskFreeBytes),
	}
}

// FromPlaceCapacity maps the message back; a nil message gives the zero value.
func FromPlaceCapacity(p *corev1.PlaceCapacity) api.PlaceCapacity {
	if p == nil {
		return api.PlaceCapacity{}
	}
	return api.PlaceCapacity{
		CPUMilli:       FromPlaceAmount(p.CpuMilli),
		MemoryBytes:    FromPlaceAmount(p.MemoryBytes),
		DiskTotalBytes: FromPlaceAmount(p.DiskTotalBytes),
		DiskFreeBytes:  FromPlaceAmount(p.DiskFreeBytes),
	}
}

// ToPlaceResources maps the plain struct to its message.
func ToPlaceResources(x api.PlaceResources) *corev1.PlaceResources {
	return &corev1.PlaceResources{
		CpuMilli:    x.CPUMilli,
		MemoryBytes: x.MemoryBytes,
		DiskBytes:   x.DiskBytes,
	}
}

// FromPlaceResources maps the message back; a nil message gives the zero value.
func FromPlaceResources(p *corev1.PlaceResources) api.PlaceResources {
	if p == nil {
		return api.PlaceResources{}
	}
	return api.PlaceResources{
		CPUMilli:    p.CpuMilli,
		MemoryBytes: p.MemoryBytes,
		DiskBytes:   p.DiskBytes,
	}
}

// ToPlacePolicy maps the plain struct to its message.
func ToPlacePolicy(x api.PlacePolicy) *corev1.PlacePolicy {
	return &corev1.PlacePolicy{
		CpuOvercommitPercent:    int64(x.CPUOvercommitPercent),
		MemoryOvercommitPercent: int64(x.MemoryOvercommitPercent),
		MinFreeDiskPercent:      int64(x.MinFreeDiskPercent),
		RejectUnknown:           x.RejectUnknown,
		ScoreMode:               x.ScoreMode,
		RegionSpreadWeight:      toInt64Ptr(x.RegionSpreadWeight),
		ProviderSpreadWeight:    toInt64Ptr(x.ProviderSpreadWeight),
	}
}

// FromPlacePolicy maps the message back; a nil message gives the zero value.
func FromPlacePolicy(p *corev1.PlacePolicy) api.PlacePolicy {
	if p == nil {
		return api.PlacePolicy{}
	}
	return api.PlacePolicy{
		CPUOvercommitPercent:    int(p.CpuOvercommitPercent),
		MemoryOvercommitPercent: int(p.MemoryOvercommitPercent),
		MinFreeDiskPercent:      int(p.MinFreeDiskPercent),
		RejectUnknown:           p.RejectUnknown,
		ScoreMode:               p.ScoreMode,
		RegionSpreadWeight:      fromInt64Ptr(p.RegionSpreadWeight),
		ProviderSpreadWeight:    fromInt64Ptr(p.ProviderSpreadWeight),
	}
}

// ToPlaceTaint maps the plain struct to its message.
func ToPlaceTaint(x api.PlaceTaint) *corev1.PlaceTaint {
	return &corev1.PlaceTaint{
		Key:    x.Key,
		Value:  x.Value,
		Effect: x.Effect,
	}
}

// FromPlaceTaint maps the message back; a nil message gives the zero value.
func FromPlaceTaint(p *corev1.PlaceTaint) api.PlaceTaint {
	if p == nil {
		return api.PlaceTaint{}
	}
	return api.PlaceTaint{
		Key:    p.Key,
		Value:  p.Value,
		Effect: p.Effect,
	}
}

// ToPlaceToleration maps the plain struct to its message.
func ToPlaceToleration(x api.PlaceToleration) *corev1.PlaceToleration {
	return &corev1.PlaceToleration{
		Key:      x.Key,
		Operator: x.Operator,
		Value:    x.Value,
		Effect:   x.Effect,
	}
}

// FromPlaceToleration maps the message back; a nil message gives the zero value.
func FromPlaceToleration(p *corev1.PlaceToleration) api.PlaceToleration {
	if p == nil {
		return api.PlaceToleration{}
	}
	return api.PlaceToleration{
		Key:      p.Key,
		Operator: p.Operator,
		Value:    p.Value,
		Effect:   p.Effect,
	}
}

// ToPlaceTerm maps the plain struct to its message.
func ToPlaceTerm(x api.PlaceTerm) *corev1.PlaceTerm {
	return &corev1.PlaceTerm{
		Key:    x.Key,
		Op:     x.Op,
		Values: x.Values,
	}
}

// FromPlaceTerm maps the message back; a nil message gives the zero value.
func FromPlaceTerm(p *corev1.PlaceTerm) api.PlaceTerm {
	if p == nil {
		return api.PlaceTerm{}
	}
	return api.PlaceTerm{
		Key:    p.Key,
		Op:     p.Op,
		Values: p.Values,
	}
}

// ToPlaceWeightedTerm maps the plain struct to its message.
func ToPlaceWeightedTerm(x api.PlaceWeightedTerm) *corev1.PlaceWeightedTerm {
	return &corev1.PlaceWeightedTerm{
		Weight: int64(x.Weight),
		Term:   ToPlaceTerm(x.Term),
	}
}

// FromPlaceWeightedTerm maps the message back; a nil message gives the zero value.
func FromPlaceWeightedTerm(p *corev1.PlaceWeightedTerm) api.PlaceWeightedTerm {
	if p == nil {
		return api.PlaceWeightedTerm{}
	}
	return api.PlaceWeightedTerm{
		Weight: int(p.Weight),
		Term:   FromPlaceTerm(p.Term),
	}
}

// ToPlaceWorkloadTerm maps the plain struct to its message.
func ToPlaceWorkloadTerm(x api.PlaceWorkloadTerm) *corev1.PlaceWorkloadTerm {
	return &corev1.PlaceWorkloadTerm{
		Match:    mapSlice(x.Match, ToPlaceTerm),
		Topology: x.Topology,
		Weight:   int64(x.Weight),
	}
}

// FromPlaceWorkloadTerm maps the message back; a nil message gives the zero value.
func FromPlaceWorkloadTerm(p *corev1.PlaceWorkloadTerm) api.PlaceWorkloadTerm {
	if p == nil {
		return api.PlaceWorkloadTerm{}
	}
	return api.PlaceWorkloadTerm{
		Match:    mapSlice(p.Match, FromPlaceTerm),
		Topology: p.Topology,
		Weight:   int(p.Weight),
	}
}

// ToPlaceAffinity maps the plain struct to its message.
func ToPlaceAffinity(x api.PlaceAffinity) *corev1.PlaceAffinity {
	return &corev1.PlaceAffinity{
		NodeRequired:  mapSlice(x.NodeRequired, ToPlaceTerm),
		NodePreferred: mapSlice(x.NodePreferred, ToPlaceWeightedTerm),
		Together:      mapSlice(x.Together, ToPlaceWorkloadTerm),
		Apart:         mapSlice(x.Apart, ToPlaceWorkloadTerm),
	}
}

// FromPlaceAffinity maps the message back; a nil message gives the zero value.
func FromPlaceAffinity(p *corev1.PlaceAffinity) api.PlaceAffinity {
	if p == nil {
		return api.PlaceAffinity{}
	}
	return api.PlaceAffinity{
		NodeRequired:  mapSlice(p.NodeRequired, FromPlaceTerm),
		NodePreferred: mapSlice(p.NodePreferred, FromPlaceWeightedTerm),
		Together:      mapSlice(p.Together, FromPlaceWorkloadTerm),
		Apart:         mapSlice(p.Apart, FromPlaceWorkloadTerm),
	}
}

// ToPlaceRequest maps the plain struct to its message.
func ToPlaceRequest(x api.PlaceRequest) *corev1.PlaceRequest {
	return &corev1.PlaceRequest{
		Candidates:  mapSlice(x.Candidates, ToCandidate),
		Selector:    x.Selector,
		Exclude:     x.Exclude,
		Prefer:      x.Prefer,
		Needs:       ToPlaceResources(x.Needs),
		Policy:      ToPlacePolicy(x.Policy),
		Peers:       x.Peers,
		Tolerations: mapSlice(x.Tolerations, ToPlaceToleration),
		Affinity:    ToPlaceAffinity(x.Affinity),
		ImageArchs:  x.ImageArchs,
	}
}

// FromPlaceRequest maps the message back; a nil message gives the zero value.
func FromPlaceRequest(p *corev1.PlaceRequest) api.PlaceRequest {
	if p == nil {
		return api.PlaceRequest{}
	}
	return api.PlaceRequest{
		Candidates:  mapSlice(p.Candidates, FromCandidate),
		Selector:    p.Selector,
		Exclude:     p.Exclude,
		Prefer:      p.Prefer,
		Needs:       FromPlaceResources(p.Needs),
		Policy:      FromPlacePolicy(p.Policy),
		Peers:       p.Peers,
		Tolerations: mapSlice(p.Tolerations, FromPlaceToleration),
		Affinity:    FromPlaceAffinity(p.Affinity),
		ImageArchs:  p.ImageArchs,
	}
}

// ToPlaceDimension maps the plain struct to its message.
func ToPlaceDimension(x api.PlaceDimension) *corev1.PlaceDimension {
	return &corev1.PlaceDimension{
		Name:        x.Name,
		Allocatable: ToPlaceAmount(x.Allocatable),
		Requested:   x.Requested,
		Need:        x.Need,
		Free:        ToPlaceAmount(x.Free),
		Shortfall:   x.Shortfall,
	}
}

// FromPlaceDimension maps the message back; a nil message gives the zero value.
func FromPlaceDimension(p *corev1.PlaceDimension) api.PlaceDimension {
	if p == nil {
		return api.PlaceDimension{}
	}
	return api.PlaceDimension{
		Name:        p.Name,
		Allocatable: FromPlaceAmount(p.Allocatable),
		Requested:   p.Requested,
		Need:        p.Need,
		Free:        FromPlaceAmount(p.Free),
		Shortfall:   p.Shortfall,
	}
}

// ToEvaluation maps the plain struct to its message.
func ToEvaluation(x api.Evaluation) *corev1.Evaluation {
	return &corev1.Evaluation{
		NodeId:           x.NodeID,
		Name:             x.Name,
		Zone:             x.Zone,
		Region:           x.Region,
		Provider:         x.Provider,
		Eligible:         x.Eligible,
		Reason:           x.Reason,
		CapacityBlocked:  x.CapacityBlocked,
		Unverified:       x.Unverified,
		HeadroomKnown:    x.HeadroomKnown,
		HeadroomPermille: int64(x.HeadroomPermille),
		Load:             int64(x.Load),
		Dimensions:       mapSlice(x.Dimensions, ToPlaceDimension),
		SoftTaints:       int64(x.SoftTaints),
		AffinityScore:    int64(x.AffinityScore),
	}
}

// FromEvaluation maps the message back; a nil message gives the zero value.
func FromEvaluation(p *corev1.Evaluation) api.Evaluation {
	if p == nil {
		return api.Evaluation{}
	}
	return api.Evaluation{
		NodeID:           p.NodeId,
		Name:             p.Name,
		Zone:             p.Zone,
		Region:           p.Region,
		Provider:         p.Provider,
		Eligible:         p.Eligible,
		Reason:           p.Reason,
		CapacityBlocked:  p.CapacityBlocked,
		Unverified:       p.Unverified,
		HeadroomKnown:    p.HeadroomKnown,
		HeadroomPermille: int(p.HeadroomPermille),
		Load:             int(p.Load),
		Dimensions:       mapSlice(p.Dimensions, FromPlaceDimension),
		SoftTaints:       int(p.SoftTaints),
		AffinityScore:    int(p.AffinityScore),
	}
}

// ToPick maps the plain struct to its message.
func ToPick(x api.Pick) *corev1.Pick {
	return &corev1.Pick{
		NodeId:     x.NodeID,
		Why:        x.Why,
		Refusal:    x.Refusal,
		Warnings:   x.Warnings,
		Considered: mapSlice(x.Considered, ToEvaluation),
	}
}

// FromPick maps the message back; a nil message gives the zero value.
func FromPick(p *corev1.Pick) api.Pick {
	if p == nil {
		return api.Pick{}
	}
	return api.Pick{
		NodeID:     p.NodeId,
		Why:        p.Why,
		Refusal:    p.Refusal,
		Warnings:   p.Warnings,
		Considered: mapSlice(p.Considered, FromEvaluation),
	}
}

// ToPlaceResult maps the plain struct to its message.
func ToPlaceResult(x api.PlaceResult) *corev1.PlaceResult {
	return &corev1.PlaceResult{
		Evaluations: mapSlice(x.Evaluations, ToEvaluation),
	}
}

// FromPlaceResult maps the message back; a nil message gives the zero value.
func FromPlaceResult(p *corev1.PlaceResult) api.PlaceResult {
	if p == nil {
		return api.PlaceResult{}
	}
	return api.PlaceResult{
		Evaluations: mapSlice(p.Evaluations, FromEvaluation),
	}
}

// ToSimRequest maps the plain struct to its message.
func ToSimRequest(x api.SimRequest) *corev1.SimRequest {
	return &corev1.SimRequest{
		Place: ToPlaceRequest(x.Place),
		Count: int64(x.Count),
	}
}

// FromSimRequest maps the message back; a nil message gives the zero value.
func FromSimRequest(p *corev1.SimRequest) api.SimRequest {
	if p == nil {
		return api.SimRequest{}
	}
	return api.SimRequest{
		Place: FromPlaceRequest(p.Place),
		Count: int(p.Count),
	}
}

// ToSimResult maps the plain struct to its message.
func ToSimResult(x api.SimResult) *corev1.SimResult {
	return &corev1.SimResult{
		Result: ToPlaceResult(x.Result),
		Picks:  mapSlice(x.Picks, ToPick),
	}
}

// FromSimResult maps the message back; a nil message gives the zero value.
func FromSimResult(p *corev1.SimResult) api.SimResult {
	if p == nil {
		return api.SimResult{}
	}
	return api.SimResult{
		Result: FromPlaceResult(p.Result),
		Picks:  mapSlice(p.Picks, FromPick),
	}
}

func ptrToDiagAttempt(x *api.DiagAttempt) *corev1.DiagAttempt {
	if x == nil {
		return nil
	}
	return ToDiagAttempt(*x)
}

func ptrFromDiagAttempt(p *corev1.DiagAttempt) *api.DiagAttempt {
	if p == nil {
		return nil
	}
	v := FromDiagAttempt(p)
	return &v
}

func ptrToDiagCrashloop(x *api.DiagCrashloop) *corev1.DiagCrashloop {
	if x == nil {
		return nil
	}
	return ToDiagCrashloop(*x)
}

func ptrFromDiagCrashloop(p *corev1.DiagCrashloop) *api.DiagCrashloop {
	if p == nil {
		return nil
	}
	v := FromDiagCrashloop(p)
	return &v
}
