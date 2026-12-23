package docker

import (
	"os"
	"regexp"
	"strings"
)

// Self is what this process can tell about the container it runs in.
type Self struct {
	// ID is a full container ID, or the short one from the hostname; empty when unknown.
	ID string
	// InContainer is true when any sign of a container was found, even with no ID.
	InContainer bool
}

var (
	// Docker bind mounts these three files from its per-container directory, in every network mode.
	selfMountID  = regexp.MustCompile(`containers/([0-9a-f]{64})/\S* /etc/(?:hostname|hosts|resolv\.conf) `)
	selfCgroupID = regexp.MustCompile(`(?:/|-)([0-9a-f]{64})(?:\.scope)?(?:/|\n|$)`)
	selfHostname = regexp.MustCompile(`^[0-9a-f]{12}$`)
)

// ReadSelf finds the container this process runs in.
func ReadSelf() Self {
	host, _ := os.Hostname()
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	return detectSelf(os.ReadFile, exists, host)
}

func detectSelf(read func(string) ([]byte, error), exists func(string) bool, hostname string) Self {
	mounts, _ := read("/proc/self/mountinfo")
	cgroup, _ := read("/proc/self/cgroup")
	if m := selfMountID.FindSubmatch(mounts); m != nil {
		return Self{ID: string(m[1]), InContainer: true}
	}
	// Nested engines append their own segment, so the last one is this process.
	if all := selfCgroupID.FindAllSubmatch(cgroup, -1); len(all) > 0 {
		return Self{ID: string(all[len(all)-1][1]), InContainer: true}
	}
	s := Self{InContainer: exists("/.dockerenv") || exists("/run/.containerenv")}
	for _, sign := range []string{"docker", "containerd", "kubepods", "libpod"} {
		// A host service such as docker.service is not a container.
		s.InContainer = s.InContainer || strings.Contains(string(cgroup), "/"+sign+"/")
	}
	if selfHostname.MatchString(hostname) {
		s.ID = hostname
	}
	return s
}
