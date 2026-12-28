package hostactions

// KeyFileTrusted implements Host; no change is ever made on Windows.
func (System) KeyFileTrusted(string, int) bool { return false }

// ref: 04b3bd293252
