package runtimesettings

import "time"

// Keys for pre-pulling a moved resource's image on the target node.
const (
	KeyNodeMovePrepull        = "node_move.prepull"
	KeyNodeMovePrepullTimeout = "node_move.prepull_timeout"
	// KeyNodeMoveSafetyCopyDays is how long a target's earlier data is kept after a move.
	KeyNodeMoveSafetyCopyDays = "node_move.safety_copy_retention_days"
	maxNodeMoveSafetyCopyDays = 3650
)

func init() {
	registerLimit(Definition{
		Key: KeyNodeMoveSafetyCopyDays, Category: CategoryDeploys, Default: "0", Env: "APP_NODE_MOVE_SAFETY_COPY_RETENTION_DAYS", Apply: ApplyLive,
		Title:       "Days to keep a node's earlier data after a move",
		Description: "When a database moves to a node that still holds data from an earlier stay, that data is copied to a volume with -premove- in its name before the move overwrites it. This is how many days such a copy is kept once the move has ended, from 0 to 3650. 0 keeps it until you remove it. A copy is only removed while the database runs and its own data volume is confirmed. The nodes moves command lists the copies. A change applies to the next check.",
	}, 0, maxNodeMoveSafetyCopyDays)
	Register(Definition{
		Key: KeyNodeMovePrepull, Category: CategoryDeploys, Kind: KindBool, Default: "true",
		Apply:       ApplyLive,
		Title:       "Pre-pull the image before a move stops the source",
		Description: "A move or drain pulls the image on the target node before it stops the source, so a large image does not add to the downtime. A failed pre-pull never fails the move. Images that need a stored registry login are not pre-pulled, and an image built on the control plane is always sent first. The next move uses a changed value.",
	})
	Register(Definition{
		Key: KeyNodeMovePrepullTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "10m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Image pre-pull time limit for a move",
		Description: "How long a move waits for the target node to pull the image before it goes on without it, from 10s to 1h. The target then pulls the rest when the resource starts.",
	})
}
