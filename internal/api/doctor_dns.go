package api

import (
	"context"
	"strings"
	"time"
)

// doctorResolverHosts are public names image pulls and git webhooks depend on.
var doctorResolverHosts = []string{"registry-1.docker.io", "ghcr.io", "github.com"}

const doctorResolverTimeout = 4 * time.Second

// doctorCheckResolver reports whether the host's resolver works at all, apart from any configured domain.
func (rt *Router) doctorCheckResolver(ctx context.Context) doctorCheckResource {
	// ref: 1057a3feada9
	const code, name = "dns_resolver", "Name resolution"
	const fix = "check the name servers in /etc/resolv.conf or systemd-resolved, then restart Docker so containers pick them up"
	ctx, cancel := context.WithTimeout(ctx, doctorResolverTimeout)
	defer cancel()
	results := make(chan string, len(doctorResolverHosts))
	for _, h := range doctorResolverHosts {
		go func() {
			if addrs, err := rt.doctorLookup(ctx, h); err != nil || len(addrs) == 0 {
				results <- h
				return
			}
			results <- ""
		}()
	}
	var failed []string
	for range doctorResolverHosts {
		if h := <-results; h != "" {
			failed = append(failed, h)
		}
	}
	res := doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "public host names resolve"}
	if len(failed) == 0 {
		return res
	}
	res.Status, res.Fix, res.DocsPath = doctorStatusWarn, fix, "/doctor"
	res.Evidence = "no answer for " + strings.Join(failed, ", ")
	res.Message = "some public host names do not resolve"
	if len(failed) == len(doctorResolverHosts) {
		res.Status = doctorStatusFail
		res.Message = "this server cannot resolve host names, so image pulls and webhooks will fail"
	}
	return res
}
