package apiclient

import "strconv"

// DomainURL is the https address clients use for domain, with the port when ingress is not on 443.
func (s IngressSettingsResource) DomainURL(domain string) string {
	port := s.PublicHTTPSPort
	if port == 0 {
		if s.TLSTerminatedUpstream {
			port = 443
		} else {
			port = s.IngressHTTPSPort
		}
	}
	if port == 0 || port == 443 {
		return "https://" + domain
	}
	return "https://" + domain + ":" + strconv.Itoa(port)
}
