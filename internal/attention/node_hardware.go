package attention

// KindNodeHardware is a failing disk, array or memory on a server other than this one.
const KindNodeHardware = "node_hardware"

// NodeHardwareItem flags damage as critical and its early signs as a warning.
func NodeHardwareItem(nodeID, name string, broken bool, detail string) Item {
	// ref: 28a299409ef8
	sev := Warning
	if broken {
		sev = Critical
	}
	it := newItem(sev, KindNodeHardware, name, SafeErrorText(detail))
	it.ID = KindNodeHardware + ":" + nodeID
	it.Title = "Hardware fault on " + name
	it.Action = "Back up now, then check the kernel log on the server"
	it.Link = linkNodes + "/" + nodeID
	it.Params = map[string]string{"node_id": nodeID}
	return it
}
