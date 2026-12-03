// Package modedetect suggests where this instance runs, from local facts only.
package modedetect

// Modes mirrors UI_MODES in web/src/lib/uiMode.ts.
const (
	ModeLaptop    = "laptop"
	ModeHomelab   = "homelab"
	ModeVPSSingle = "vps-single"
	ModeVPSMulti  = "vps-multi"
	ModeTeamK8s   = "team-k8s"
	ModeIaC       = "iac"
)

// Confidence levels. Low never carries a mode.
const (
	High   = "high"
	Medium = "medium"
	Low    = "low"
)

// Reason codes, translated by the dashboard.
const (
	ReasonManagedVM       = "managed_vm"
	ReasonLocalMode       = "local_mode"
	ReasonKubernetes      = "kubernetes"
	ReasonGitSync         = "git_sync"
	ReasonSeveralPublic   = "several_public"
	ReasonSeveralHome     = "several_home"
	ReasonOnePublic       = "one_public"
	ReasonOneCloud        = "one_cloud"
	ReasonOneHome         = "one_home"
	ReasonNotEnoughSignal = "unsure"
)

var reasonText = map[string]string{
	ReasonManagedVM:       "Levelrail runs in the private virtual machine it made on this computer.",
	ReasonLocalMode:       "Levelrail runs as a local instance that only this computer can open.",
	ReasonKubernetes:      "A Kubernetes cluster is connected.",
	ReasonGitSync:         "Stacks are kept in sync from a Git repository.",
	ReasonSeveralPublic:   "Several servers are connected and this one is reachable from the internet.",
	ReasonSeveralHome:     "Several servers are connected on a home network.",
	ReasonOnePublic:       "One server with a public internet address.",
	ReasonOneCloud:        "One server at a cloud provider.",
	ReasonOneHome:         "One server with only a home network address.",
	ReasonNotEnoughSignal: "There is not enough to tell where this runs.",
}

// Facts are what the server can see without asking anything outside itself.
type Facts struct {
	ManagedVM bool
	LocalMode bool
	// Agents is the number of joined servers besides the control plane host.
	Agents      int
	K8sClusters int
	GitSyncs    int
	// PublicIPv4 is true when an interface holds a public IPv4 address.
	PublicIPv4 bool
	// HomeLAN is true when every private IPv4 address is in 192.168.0.0/16.
	HomeLAN bool
	// CloudHost is true when the machine's own firmware names a cloud provider.
	CloudHost bool
}

// Suggestion is a mode guess. An empty Mode means nothing should be preselected.
type Suggestion struct {
	Mode       string
	Confidence string
	Code       string
	Reason     string
}

func suggest(mode, confidence, code string) Suggestion {
	// ref: 9d5673dc2c94
	return Suggestion{Mode: mode, Confidence: confidence, Code: code, Reason: reasonText[code]}
}

// Detect ranks the facts: what the instance is, then how it is used, then its network.
func Detect(f Facts) Suggestion {
	internet := f.PublicIPv4 || f.CloudHost
	switch {
	case f.ManagedVM:
		return suggest(ModeLaptop, High, ReasonManagedVM)
	case f.LocalMode:
		return suggest(ModeLaptop, High, ReasonLocalMode)
	case f.K8sClusters > 0:
		return suggest(ModeTeamK8s, Medium, ReasonKubernetes)
	case f.GitSyncs > 0:
		return suggest(ModeIaC, Medium, ReasonGitSync)
	case f.Agents > 0 && internet:
		return suggest(ModeVPSMulti, Medium, ReasonSeveralPublic)
	case f.Agents > 0 && f.HomeLAN:
		return suggest(ModeHomelab, Medium, ReasonSeveralHome)
	case f.Agents == 0 && f.PublicIPv4:
		return suggest(ModeVPSSingle, Medium, ReasonOnePublic)
	case f.Agents == 0 && f.CloudHost:
		return suggest(ModeVPSSingle, Medium, ReasonOneCloud)
	case f.Agents == 0 && f.HomeLAN:
		return suggest(ModeHomelab, Medium, ReasonOneHome)
	}
	return suggest("", Low, ReasonNotEnoughSignal)
}
