package egress

// DenialCount is how often one plugin was refused for one reason.
type DenialCount struct {
	Plugin string `json:"plugin"`
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
	// LastDenied is the UTC time of the latest refusal (RFC 3339).
	LastDenied string `json:"last_denied,omitempty"`
}
