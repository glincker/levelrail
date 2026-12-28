package attention

// KindStoragePool is a ZFS pool or Btrfs filesystem that is degraded or has errors.
const KindStoragePool = "storage_pool"

// StoragePoolItem is critical when the pool is not fully usable.
func StoragePoolItem(nodeID, name, detail string, degraded bool) Item {
	// ref: dc05850a41e3
	sev := Warning
	if degraded {
		sev = Critical
	}
	it := newItem(sev, KindStoragePool, name, detail)
	it.ID = KindStoragePool + ":" + name
	it.Title = "Storage pool " + name + " needs attention"
	it.Action = "Back up now, check the pool status and replace the failing disk"
	it.Link = linkNodes
	if nodeID != "" {
		it.Link += "/" + nodeID
	}
	it.Params = map[string]string{"node_id": nodeID, "pool": name}
	return it
}
