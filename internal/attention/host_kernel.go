package attention

import "fmt"

// KindHostKernel is a kernel fault: an OOM kill, a disk error or a read-only remount.
const KindHostKernel = "host_kernel"

// HostKernelFault is what one feed item is built from.
type HostKernelFault struct {
	NodeID, NodeName string
	// Cause is the hostkernel event kind.
	Cause           string
	App, Container  string
	Process, Device string
	Count           int
}

// HostKernelItem names the affected app when the fault can be tied to one.
func HostKernelItem(f HostKernelFault) Item {
	// ref: 2c8e618e2b73
	subject, title, action, sev := f.Device, "Disk errors on "+f.NodeName, "Back up now and check the disk", Critical
	switch f.Cause {
	case "oom_kill":
		sev, subject = Warning, f.App
		if subject == "" {
			subject = f.Container
		}
		if subject == "" {
			subject = f.Process
		}
		title = "The host killed " + subject + " for running out of memory"
		action = "Raise the memory limit, add swap or free memory on the server"
	case "read_only_remount":
		title = "A filesystem on " + f.NodeName + " is now read-only"
		action = "Back up now, check the disk, then repair and remount"
	}
	it := newItem(sev, KindHostKernel, subject, fmt.Sprintf("Seen %d time(s) in the kernel log", f.Count))
	it.ID = KindHostKernel + ":" + f.NodeID + ":" + f.Cause + ":" + subject
	it.Title, it.Action = title, action
	it.Link = linkNodes
	if f.NodeID != "" {
		it.Link += "/" + f.NodeID
	}
	if f.App != "" {
		it.Link = linkApps + f.App
	}
	it.Params = map[string]string{"node_id": f.NodeID, "cause": f.Cause, "app": f.App, "device": f.Device, "process": f.Process}
	return it
}
