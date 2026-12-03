package application

import (
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// refuseRemoteNoNewPrivilegesOff fails closed: the agent wire format does not carry the
// override, so a remote node would silently keep no-new-privileges on.
func (c *Controller) refuseRemoteNoNewPrivilegesOff(desired *store.DesiredService) error {
	if desired.Runtime == nil || desired.Runtime.NoNewPrivileges == nil || *desired.Runtime.NoNewPrivileges {
		return nil
	}
	local := ""
	if c.meshDB != nil {
		local = c.meshDB.LocalNodeID
	}
	if SameNode(desired.NodeID, "", local) {
		return nil
	}
	return fmt.Errorf("runtime.no_new_privileges false is not supported on remote node %q", desired.NodeID)
}
