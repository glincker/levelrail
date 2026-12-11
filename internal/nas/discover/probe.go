package discover

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"sync"
)

type probeJob struct {
	ip  netip.Addr
	svc service
}

// probe dials every service port on up to o.MaxHosts addresses with o.Workers
// goroutines, and reports whether the cap left addresses out.
func probe(ctx context.Context, o Options, nets []target, own map[netip.Addr]bool, f *found) (truncated bool) {
	// ref: d697aa772804
	jobs := make(chan probeJob)
	var wg sync.WaitGroup
	for range o.Workers {
		wg.Go(func() {
			for j := range jobs {
				if open(ctx, o, j) {
					f.add(j.ip, "", "", j.svc.id)
				}
			}
		})
	}
	defer wg.Wait()
	defer close(jobs)

	count := 0
	for _, t := range nets {
		// Skips the network address, and stops before the broadcast address.
		for ip := t.prefix.Addr().Next(); t.prefix.Contains(ip.Next()); ip = ip.Next() {
			if own[ip] {
				continue
			}
			if count == o.MaxHosts {
				return true
			}
			count++
			for _, s := range services {
				select {
				case jobs <- probeJob{ip: ip, svc: s}:
				case <-ctx.Done():
					return false
				}
			}
		}
	}
	return false
}

func open(ctx context.Context, o Options, j probeJob) bool {
	ctx, cancel := context.WithTimeout(ctx, o.DialTimeout)
	defer cancel()
	conn, err := o.Dial(ctx, "tcp", net.JoinHostPort(j.ip.String(), strconv.Itoa(j.svc.port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
