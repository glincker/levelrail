package lanname

// SeenAddress is the server's private address and subnet the last time the operator accepted them.
type SeenAddress struct {
	IP     string `json:"ip"`
	Subnet string `json:"subnet"`
}

// AddressMove describes a change between the accepted and the current address.
type AddressMove struct {
	Moved         bool `json:"moved"`
	SubnetChanged bool `json:"subnet_changed"`
}

// CompareAddress reports a move only when both addresses are known: a down interface is not a move.
func CompareAddress(seen, now SeenAddress) AddressMove {
	// ref: 31d26c5e2692
	if seen.IP == "" || now.IP == "" {
		return AddressMove{}
	}
	return AddressMove{Moved: seen.IP != now.IP, SubnetChanged: seen.Subnet != now.Subnet}
}
