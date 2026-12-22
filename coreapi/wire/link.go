package wire

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
)

// maxLinkErrorText caps free text that may have come from a peer.
const maxLinkErrorText = 300

var knownLinkCodes = map[string]bool{
	api.LinkCodeRefused: true, api.LinkCodeInvalid: true, api.LinkCodeTooLarge: true, api.LinkCodeConflict: true,
	api.LinkCodeExpired: true, api.LinkCodeDuplicate: true, api.LinkCodeBusy: true, api.LinkCodeUnavailable: true,
	api.LinkCodeInternal: true,
}

// ToLinkError maps err to its message. An untyped error keeps no text, so internals never leak.
func ToLinkError(err error) *corev1.LinkError {
	if err == nil {
		return nil
	}
	var le *api.LinkError
	if !errors.As(err, &le) {
		return &corev1.LinkError{Code: api.LinkCodeInternal}
	}
	return &corev1.LinkError{Code: le.Code, Message: capText(le.Message)}
}

// FromLinkError maps the message back; nil gives a nil error.
func FromLinkError(p *corev1.LinkError) error {
	if p == nil {
		return nil
	}
	code := p.GetCode()
	if !knownLinkCodes[code] {
		code = api.LinkCodeInternal
	}
	return &api.LinkError{Code: code, Message: capText(p.GetMessage())}
}

// LinkStatusError wraps err for a LinkService method so the code survives gRPC.
func LinkStatusError(err error) error {
	if err == nil {
		return nil
	}
	le := ToLinkError(err)
	st, derr := status.New(codes.FailedPrecondition, le.GetCode()).WithDetails(le)
	if derr != nil {
		return status.Error(codes.FailedPrecondition, le.GetCode())
	}
	return st.Err()
}

// LinkErrorFromStatus reads a LinkService failure. Without a typed detail the role counts as unavailable.
func LinkErrorFromStatus(err error) error {
	if err == nil {
		return nil
	}
	st, _ := status.FromError(err)
	for _, d := range st.Details() {
		if le, ok := d.(*corev1.LinkError); ok {
			return FromLinkError(le)
		}
	}
	if st.Code() == codes.ResourceExhausted {
		return &api.LinkError{Code: api.LinkCodeTooLarge}
	}
	return &api.LinkError{Code: api.LinkCodeUnavailable}
}

func capText(s string) string {
	r := []rune(s)
	if len(r) > maxLinkErrorText {
		return string(r[:maxLinkErrorText])
	}
	return string(r)
}

// ToLinkStart maps the plain struct to its message.
func ToLinkStart(x api.LinkStart) *corev1.LinkStartRequest {
	return &corev1.LinkStartRequest{
		ListenAddresses: x.ListenAddresses,
		Limits: &corev1.LinkLimits{
			MaxMessageBytes: x.Limits.MaxMessageBytes, MaxStateBytes: x.Limits.MaxStateBytes, MaxInflight: x.Limits.MaxInflight,
		},
		Links: mapSlice(x.Links, func(s api.LinkState) *corev1.LinkState {
			return &corev1.LinkState{LinkId: s.LinkID, State: s.State, Version: s.Version, Phase: s.Phase}
		}),
	}
}

// FromLinkStart maps the message back.
func FromLinkStart(p *corev1.LinkStartRequest) api.LinkStart {
	l := p.GetLimits()
	return api.LinkStart{
		ListenAddresses: p.GetListenAddresses(),
		Limits:          api.LinkLimits{MaxMessageBytes: l.GetMaxMessageBytes(), MaxStateBytes: l.GetMaxStateBytes(), MaxInflight: l.GetMaxInflight()},
		Links: mapSlice(p.GetLinks(), func(s *corev1.LinkState) api.LinkState {
			return api.LinkState{LinkID: s.GetLinkId(), State: s.GetState(), Version: s.GetVersion(), Phase: s.GetPhase()}
		}),
	}
}

// ToLinkPairing maps the plain struct to its message.
func ToLinkPairing(x api.LinkPairing) *corev1.LinkPairing {
	return &corev1.LinkPairing{Phrase: x.Phrase, PeerName: x.PeerName, PeerAddress: x.PeerAddress, PeerKeyHash: x.PeerKeyHash, ExpiresAtUnix: x.ExpiresAtUnix}
}

// FromLinkPairing maps the message back; a nil message gives the zero value.
func FromLinkPairing(p *corev1.LinkPairing) api.LinkPairing {
	return api.LinkPairing{Phrase: p.GetPhrase(), PeerName: p.GetPeerName(), PeerAddress: p.GetPeerAddress(), PeerKeyHash: p.GetPeerKeyHash(), ExpiresAtUnix: p.GetExpiresAtUnix()}
}

// ToLinkStatus maps the plain struct to its message.
func ToLinkStatus(x api.LinkStatus) *corev1.LinkStatus {
	return &corev1.LinkStatus{
		ServerVersion: x.ServerVersion, ObservedAtUnix: x.ObservedAtUnix, Truncated: x.Truncated,
		Apps: mapSlice(x.Apps, func(a api.LinkAppStatus) *corev1.LinkAppStatus {
			return &corev1.LinkAppStatus{Project: a.Project, Name: a.Name, Health: a.Health, Version: a.Version, LastDeployAtUnix: a.LastDeployAtUnix, LastDeployResult: a.LastDeployResult}
		}),
		Nodes: mapSlice(x.Nodes, func(n api.LinkNodeStatus) *corev1.LinkNodeStatus {
			return &corev1.LinkNodeStatus{Name: n.Name, Online: n.Online}
		}),
	}
}

// FromLinkStatus maps the message back; a nil message gives the zero value.
func FromLinkStatus(p *corev1.LinkStatus) api.LinkStatus {
	return api.LinkStatus{
		ServerVersion: p.GetServerVersion(), ObservedAtUnix: p.GetObservedAtUnix(), Truncated: p.GetTruncated(),
		Apps: mapSlice(p.GetApps(), func(a *corev1.LinkAppStatus) api.LinkAppStatus {
			return api.LinkAppStatus{Project: a.GetProject(), Name: a.GetName(), Health: a.GetHealth(), Version: a.GetVersion(), LastDeployAtUnix: a.GetLastDeployAtUnix(), LastDeployResult: a.GetLastDeployResult()}
		}),
		Nodes: mapSlice(p.GetNodes(), func(n *corev1.LinkNodeStatus) api.LinkNodeStatus {
			return api.LinkNodeStatus{Name: n.GetName(), Online: n.GetOnline()}
		}),
	}
}

// ToLinkDeploy maps the plain struct to its message.
func ToLinkDeploy(x api.LinkDeploy) *corev1.LinkDeployRequest {
	return &corev1.LinkDeployRequest{
		LinkId: x.LinkID, DeployId: x.DeployID, Project: x.Project, App: x.App,
		GitRef: x.GitRef, ImageDigest: x.ImageDigest, ExpiresAtUnix: x.ExpiresAtUnix, UserLabel: x.UserLabel,
	}
}

// FromLinkDeploy maps the message back; a nil message gives the zero value.
func FromLinkDeploy(p *corev1.LinkDeployRequest) api.LinkDeploy {
	return api.LinkDeploy{
		LinkID: p.GetLinkId(), DeployID: p.GetDeployId(), Project: p.GetProject(), App: p.GetApp(),
		GitRef: p.GetGitRef(), ImageDigest: p.GetImageDigest(), ExpiresAtUnix: p.GetExpiresAtUnix(), UserLabel: p.GetUserLabel(),
	}
}

// ToLinkDeployResult maps the plain struct to its message.
func ToLinkDeployResult(x api.LinkDeployResult) *corev1.LinkDeployResult {
	return &corev1.LinkDeployResult{Outcome: x.Outcome, AttemptId: x.AttemptID, Reason: x.Reason}
}

// FromLinkDeployResult maps the message back; a nil message gives the zero value.
func FromLinkDeployResult(p *corev1.LinkDeployResult) api.LinkDeployResult {
	return api.LinkDeployResult{Outcome: p.GetOutcome(), AttemptID: p.GetAttemptId(), Reason: p.GetReason()}
}

// ToLinkEvent maps the plain struct to its message.
func ToLinkEvent(x api.LinkEvent) *corev1.LinkEvent {
	out := &corev1.LinkEvent{Kind: x.Kind, Detail: x.Detail}
	if x.Pairing != nil {
		out.Pairing = ToLinkPairing(*x.Pairing)
	}
	return out
}

// FromLinkEvent maps the message back.
func FromLinkEvent(p *corev1.LinkEvent) api.LinkEvent {
	out := api.LinkEvent{Kind: p.GetKind(), Detail: p.GetDetail()}
	if p.GetPairing() != nil {
		v := FromLinkPairing(p.GetPairing())
		out.Pairing = &v
	}
	return out
}
