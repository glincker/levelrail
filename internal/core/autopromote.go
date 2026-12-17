package core

// Auto-promote verdicts.
const (
	AutoPromoteDeploy = "promote"
	AutoPromoteHold   = "hold"
	AutoPromoteWait   = "wait"
)

// Reasons an app is waiting; stable codes so clients can translate them.
const (
	AutoPromoteWaitNoRelease  = "no_release"
	AutoPromoteWaitNoDigest   = "no_digest"
	AutoPromoteWaitDone       = "already_promoted"
	AutoPromoteWaitDeploying  = "deploy_running"
	AutoPromoteWaitUnhealthy  = "unhealthy"
	AutoPromoteWaitSoaking    = "soaking"
	AutoPromoteWaitBlocked    = "blocked"
	AutoPromoteWaitFrozen     = "frozen"
	AutoPromoteWaitNoApprover = "not_allowed"
)

// AutoPromoteFacts is what the decider sees about one app's current release.
type AutoPromoteFacts struct {
	Release          string
	Unpinned         bool
	AlreadyPromoted  bool
	DeployRunning    bool
	Healthy          bool
	RemainingSeconds int64
	Blocked          bool
	Frozen           bool
	Allowed          bool
	TargetProtected  bool
}

// AutoPromoteVerdict says to deploy, file an approval hold, or wait and why.
type AutoPromoteVerdict struct {
	Action string
	Reason string
}

// JudgeAutoPromote is the basic built-in rule: a healthy, soaked, new release
// moves on; a protected target always goes to a human.
func JudgeAutoPromote(f AutoPromoteFacts) AutoPromoteVerdict {
	// ref: 1be86d3e0a6b
	wait := func(reason string) AutoPromoteVerdict {
		return AutoPromoteVerdict{Action: AutoPromoteWait, Reason: reason}
	}
	switch {
	case f.Unpinned:
		return wait(AutoPromoteWaitNoDigest)
	case f.Release == "":
		return wait(AutoPromoteWaitNoRelease)
	case f.AlreadyPromoted:
		return wait(AutoPromoteWaitDone)
	case !f.Allowed:
		return wait(AutoPromoteWaitNoApprover)
	case f.DeployRunning:
		return wait(AutoPromoteWaitDeploying)
	case !f.Healthy:
		return wait(AutoPromoteWaitUnhealthy)
	case f.RemainingSeconds > 0:
		return wait(AutoPromoteWaitSoaking)
	case f.Blocked:
		return wait(AutoPromoteWaitBlocked)
	case f.Frozen:
		return wait(AutoPromoteWaitFrozen)
	case f.TargetProtected:
		return AutoPromoteVerdict{Action: AutoPromoteHold}
	}
	return AutoPromoteVerdict{Action: AutoPromoteDeploy}
}
