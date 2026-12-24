package diagnose

// NodeMajorRequired returns the Node major the failure output asks for, the
// same one the Node version cause suggests. Only a small number leaves the log.
func NodeMajorRequired(in Input) (int, bool) {
	_, m, ok := firstMatchAny(in.lines(), nodeEngineRes)
	if !ok {
		return 0, false
	}
	return nodeMajor(m[1])
}
