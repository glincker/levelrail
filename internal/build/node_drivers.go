package build

// OffersDriver reports whether the node can run driver; an older agent that advertises nothing runs buildkit only.
func (n NodeInfo) OffersDriver(driver string) bool { return n.offersDriver(driver) }
