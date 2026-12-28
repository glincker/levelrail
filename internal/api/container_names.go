package api

import "context"

// ContainerNamer maps container ids on this host to their names.
type ContainerNamer interface {
	ContainerNames(ctx context.Context) (map[string]string, error)
}

// ref: 8f76cbe3187c
