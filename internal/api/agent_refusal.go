package api

import "net/http"

// The only next steps a refusal may name. None of them is a way around a safeguard.
const (
	agentNextWait      = "wait"
	agentNextAskPerson = "ask_a_person"
	agentNextNarrow    = "narrow_the_target"
)

const (
	agentReasonDisabled    = "agent_disabled"
	agentReasonModeLimit   = "agent_mode_limit"
	agentReasonEnvLimit    = "agent_environment_limit"
	agentReasonHumanOnly   = "agent_human_only"
	agentReasonOutOfScope  = "agent_out_of_scope"
	agentReasonNoReach     = "agent_no_production_reach"
	agentReasonNoApprovals = "agent_approvals_unavailable"
	agentReasonCapReached  = "agent_cap_reached"
	agentReasonRefused     = "agent_refused"
)

type agentRefusalAdvice struct{ reason, next string }

var agentRefusalByMessage = map[string]agentRefusalAdvice{
	msgAgentDisabled:       {agentReasonDisabled, agentNextAskPerson},
	msgAgentModeLimit:      {agentReasonModeLimit, agentNextAskPerson},
	msgAgentEnvLimit:       {agentReasonEnvLimit, agentNextAskPerson},
	msgAgentNoPosture:      {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoDataRecovery: {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoLogAlerts:    {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoDelivery:     {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoApprove:      {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoSelfAdmin:    {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoSafety:       {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoLift:         {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoAccounts:     {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoHostRead:     {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentNoCrontab:      {agentReasonHumanOnly, agentNextAskPerson},
	msgAgentOutOfScope:     {agentReasonOutOfScope, agentNextNarrow},
	msgAgentOutsidePass:    {agentReasonOutOfScope, agentNextNarrow},
	msgAgentNoProduction:   {agentReasonNoReach, agentNextAskPerson},
	msgAgentNoApprovals:    {agentReasonNoApprovals, agentNextAskPerson},
}

// agentRefusalFor reads a verdict already made. An unknown one is left to a person.
func agentRefusalFor(status int, msg string) agentRefusalAdvice {
	// ref: 8f6a9e5db3b8
	if a, ok := agentRefusalByMessage[msg]; ok {
		return a
	}
	// The only 429 the agent gate answers is a spent daily cap.
	if status == http.StatusTooManyRequests {
		return agentRefusalAdvice{agentReasonCapReached, agentNextWait}
	}
	return agentRefusalAdvice{agentReasonRefused, agentNextAskPerson}
}

type agentRefusalBody struct {
	apiError
	ReasonCode string `json:"reason_code"`
	Next       string `json:"next"`
}

// writeAgentRefusal keeps the status, message and code, and adds the reason and next step.
func writeAgentRefusal(w http.ResponseWriter, status int, msg string) {
	a := agentRefusalFor(status, msg)
	writeJSON(w, status, agentRefusalBody{
		apiError:   apiError{Error: msg, Code: errorCodeForStatus(status), RequestID: w.Header().Get(requestIDHeader)},
		ReasonCode: a.reason, Next: a.next,
	})
}
