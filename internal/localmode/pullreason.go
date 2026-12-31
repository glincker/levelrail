package localmode

import "strings"

// pullReasons match what Docker and Podman print, lower cased. The first hit wins.
var pullReasons = []struct {
	signs []string
	text  string
}{
	{[]string{"docker-credential-", "error getting credentials"},
		"The sign-in helper named in the Docker config is not installed. Remove \"credsStore\" from the config or install the helper."},
	{[]string{"x509:", "certificate signed by unknown authority", "failed to verify certificate"},
		"The engine does not trust the network's certificate. The engine has its own trust list; add the company certificate there, or use \"vm init\", which can take it."},
	{[]string{"toomanyrequests", "too many requests", "rate limit"},
		"The registry limits how many downloads this address may make. Wait, or sign in to the registry."},
	{[]string{"no such host", "server misbehaving", "temporary failure in name resolution", "lookup "},
		"The engine could not look up the registry's name. Check its network, VPN and DNS."},
	{[]string{"no space left on device"},
		"The engine's disk is full. Remove unused images or give the engine more disk."},
	{[]string{"manifest unknown", "not found: manifest", "manifest for", "name unknown"},
		"That image version is not published. Check the tag, or update this command."},
	{[]string{"i/o timeout", "connection refused", "network is unreachable", "tls handshake timeout"},
		"The engine could not reach the registry. Check its network and proxy settings."},
}

// ExplainPull puts the cause and next step above the engine's own message. An unknown message
// comes back unchanged.
func ExplainPull(msg string) string {
	// ref: 4a614f5ec64c
	low := strings.ToLower(msg)
	for _, r := range pullReasons {
		for _, s := range r.signs {
			if strings.Contains(low, s) {
				return r.text + "\n" + msg
			}
		}
	}
	return msg
}
