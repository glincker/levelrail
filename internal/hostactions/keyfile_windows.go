package hostactions

// KeyFileTrusted implements Host; no change is ever made on Windows.
func (System) KeyFileTrusted(string, int) bool { return false }
