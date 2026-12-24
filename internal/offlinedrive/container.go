package offlinedrive

import (
	"fmt"
	"os"
)

// InContainer reports whether this process runs inside a container.
func InContainer() bool {
	// ref: 5973384ae846
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

// ContainerHint says how to give a containerized Levelrail the drive folder.
func ContainerHint(dir string) string {
	return fmt.Sprintf("If Levelrail runs in a container, recreate it with -v %s:%s:rslave so it sees the drive.", dir, dir)
}
