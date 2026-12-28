package attention

// KindDiskRising is a disk whose error counters grew.
const KindDiskRising = "disk_rising"

// DiskRisingItem warns before SMART itself reports a failure.
func DiskRisingItem(nodeID, nodeName, disk, detail string) Item {
	// ref: bc62268c9d12
	it := newItem(Warning, KindDiskRising, disk, detail)
	it.ID = KindDiskRising + ":" + nodeID + ":" + disk
	it.Title = "Disk " + disk + " on " + nodeName + " is getting worse"
	it.Action = "Back up now, run a long self-test and plan a replacement"
	it.Link = linkNodes
	if nodeID != "" {
		it.Link += "/" + nodeID
	}
	it.Params = map[string]string{"node_id": nodeID, "disk": disk}
	return it
}
