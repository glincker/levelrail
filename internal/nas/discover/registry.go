package discover

import "strings"

// Service ids reported on a host.
const (
	ServiceSMB       = "smb"
	ServiceNFS       = "nfs"
	ServiceSSH       = "ssh"
	ServiceDockerAPI = "docker-api"
	ServiceDockerTLS = "docker-tls"
)

type service struct {
	id string
	// port is probed over TCP.
	port int
	// mdnsType is the advertised DNS-SD type, "" when none exists.
	mdnsType string
}

// services drives the TCP probe, the mDNS questions and the order services are listed in.
var services = []service{
	{id: ServiceSMB, port: 445, mdnsType: "_smb._tcp"},
	{id: ServiceNFS, port: 2049, mdnsType: "_nfs._tcp"},
	{id: ServiceSSH, port: 22, mdnsType: "_ssh._tcp"},
	{id: ServiceDockerAPI, port: 2375},
	{id: ServiceDockerTLS, port: 2376},
}

// deviceInfoType carries model strings but no service of its own.
const deviceInfoType = "_device-info._tcp"

// vendors maps a vendor id to words that identify it in an advertised name or TXT string.
var vendors = []struct {
	id    string
	words []string
}{
	{"synology", []string{"synology", "diskstation", "rackstation"}},
	{"truenas", []string{"truenas", "freenas"}},
	{"unraid", []string{"unraid"}},
	{"qnap", []string{"qnap"}},
}

func vendorOf(texts ...string) string {
	// ref: 669e03bf6977
	for _, t := range texts {
		t = strings.ToLower(t)
		for _, v := range vendors {
			for _, w := range v.words {
				if strings.Contains(t, w) {
					return v.id
				}
			}
		}
	}
	return ""
}
