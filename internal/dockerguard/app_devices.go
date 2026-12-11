package dockerguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Device classes an admin may grant to an app.
const (
	DeviceClassSerial = "serial"
	DeviceClassVideo  = "video"
	DeviceClassRender = "gpu-render"
)

// ErrDeviceNotAllowed wraps every refusal of a device path.
var ErrDeviceNotAllowed = errors.New("device not allowed")

// appDeviceClasses is narrower than grantableDevice: no whole /dev/dri and no card nodes.
var appDeviceClasses = []struct {
	class string
	re    *regexp.Regexp
}{
	{DeviceClassSerial, regexp.MustCompile(`^/dev/tty(USB|ACM)[0-9]+$`)},
	{DeviceClassVideo, regexp.MustCompile(`^/dev/video[0-9]+$`)},
	{DeviceClassRender, regexp.MustCompile(`^/dev/dri/renderD[0-9]+$`)},
}

// AppDeviceClass returns the class of a literal device path, empty when it is not allowlisted.
func AppDeviceClass(p string) string {
	// ref: da21fbca7fbe
	for _, c := range appDeviceClasses {
		if c.re.MatchString(p) {
			return c.class
		}
	}
	return ""
}

// DeviceFS is the host view a device path is verified against.
type DeviceFS struct {
	EvalSymlinks func(string) (string, error)
	Stat         func(string) (fs.FileInfo, error)
	// Blind marks a process that cannot see the Docker host's /dev (container or remote daemon).
	Blind bool
}

// HostDeviceFS reads this process's own filesystem.
func HostDeviceFS() DeviceFS {
	return DeviceFS{EvalSymlinks: filepath.EvalSymlinks, Stat: os.Stat, Blind: hostDevicesHidden(os.Getenv, fileExists)}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// hostDevicesHidden reports whether this process's /dev may not be the Docker daemon's.
func hostDevicesHidden(getenv func(string) string, exists func(string) bool) bool {
	if exists("/.dockerenv") || exists("/run/.containerenv") {
		return true
	}
	for _, k := range []string{"APP_CONTAINER_RUNTIME_SOCKET", "DOCKER_HOST"} {
		v := strings.TrimSpace(getenv(k))
		if v != "" && !strings.HasPrefix(v, "unix://") && !strings.HasPrefix(v, "/") {
			return true
		}
	}
	return false
}

// Resolve checks p and returns the node to map: p, or what it links to inside the same class.
// A host that cannot be seen refuses everything, since nothing can be verified there.
func (d DeviceFS) Resolve(p string) (string, error) {
	class := AppDeviceClass(p)
	if class == "" {
		return "", fmt.Errorf("%w: %q is not a serial (/dev/ttyUSB0, /dev/ttyACM0), video (/dev/video0) or GPU render (/dev/dri/renderD128) device", ErrDeviceNotAllowed, p)
	}
	if d.Blind {
		return "", fmt.Errorf("%w: cannot verify %s because the control plane runs in a container or uses a remote Docker daemon; run it directly on the Docker host to grant devices", ErrDeviceNotAllowed, p)
	}
	resolved, err := d.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("%w: cannot read %s: %w", ErrDeviceNotAllowed, p, err)
	}
	if AppDeviceClass(resolved) != class {
		return "", fmt.Errorf("%w: %s resolves to %s, outside the %s class", ErrDeviceNotAllowed, p, resolved, class)
	}
	info, err := d.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("%w: cannot read %s: %w", ErrDeviceNotAllowed, resolved, err)
	}
	if info.Mode()&fs.ModeCharDevice == 0 {
		return "", fmt.Errorf("%w: %s is not a character device", ErrDeviceNotAllowed, resolved)
	}
	return resolved, nil
}
