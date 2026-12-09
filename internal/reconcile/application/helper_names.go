package application

// InitContainerName is the container an init step of service runs in.
func InitContainerName(service, step string) string {
	// ref: 86618b5b1a78
	return service + processSep + "init-" + step
}

// SidecarContainerName is the container of sidecar name beside app container target.
func SidecarContainerName(target, name string) string { return sidecarName(target, name) }
