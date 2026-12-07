package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
)

func TestTunnelBlockedOriginStatus(t *testing.T) {
	command := cloudflaretunnel.FirewallCommandPrefix + "10.88.0.0/24 to any port 443 proto tcp"
	status, notice := cloudflareTunnelStatus([]reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse,
		Reason: cloudflaretunnel.ReasonOriginBlocked, Message: "blocked\n" + command,
	}})
	message, subnet, commands := splitFirewallNotice(notice)
	if status != tunnelStatusDegraded || message != "blocked" || subnet != "10.88.0.0/24" || len(commands) != 1 || commands[0] != command {
		t.Errorf("got %q %q %q %v", status, message, subnet, commands)
	}
}
