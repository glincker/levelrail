package ingress

import "strings"

// PreviewWildcard describes the one wildcard certificate subject for a preview domain.
type PreviewWildcard struct {
	// Domain is the preview domain without the leading "*.". Empty means off.
	Domain string
	// Keep lists hosts under Domain that stay on their own certificates, such as
	// the dashboard host and reserved labels.
	Keep []string
	// Hosts lists the hosts of real preview deploys. Only these collapse into the
	// wildcard; every other host, even one label under Domain, keeps its own subject.
	Hosts []string
}

// certSubjects swaps the per-preview subjects for one wildcard subject. It
// returns hosts unchanged when the feature is off or no DNS-01 provider exists,
// so the off case is byte-identical to a build without it.
func (p PreviewWildcard) certSubjects(hosts []string, hasDNS bool) []string {
	domain := strings.ToLower(strings.Trim(p.Domain, "."))
	if domain == "" || !hasDNS {
		return hosts
	}
	wild := "*." + domain
	keep := map[string]bool{}
	for _, k := range p.Keep {
		keep[strings.ToLower(k)] = true
	}
	previews := map[string]bool{}
	for _, h := range p.Hosts {
		previews[strings.ToLower(h)] = true
	}
	out := make([]string, 0, len(hosts)+1)
	haveWild := false
	for _, h := range hosts {
		lh := strings.ToLower(h)
		switch {
		case lh == wild:
			haveWild = true
			out = append(out, h)
		case previews[lh] && oneLabelUnder(lh, domain) && !keep[lh]:
			// covered by the wildcard subject
		default:
			out = append(out, h)
		}
	}
	if !haveWild {
		out = append(out, wild)
	}
	return out
}

func oneLabelUnder(host, domain string) bool {
	label, ok := strings.CutSuffix(host, "."+domain)
	return ok && label != "" && !strings.Contains(label, ".") && label != "*"
}
