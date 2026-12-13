package ingress

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A keep-alive client looping POSTs, which it never retries, must see no error
// while the config reloads under it: the old server's idle close must not race it.
func TestReload_KeepAliveLoopSeesNoErrors(t *testing.T) {
	r := newReloadRig(t, 0, []string{"h1", "h2"})
	old, next := tickBackend(t), tickBackend(t)
	app := ProxyRoute{Hosts: []string{"app.test"}, BackendDial: old}
	r.apply(app)
	base := "https://" + r.addr
	waitServing(t, h1Client(), base+"/one")
	clients := map[string]func() error{
		"h1": keptAlive(t, h1Client(), base+"/one"),
		"h2": keptAlive(t, h2Client(), base+"/one"),
	}

	var stop atomic.Bool
	var wg sync.WaitGroup
	var sent atomic.Int64
	errs := make(chan string, 64)
	for name, do := range clients {
		for _, pause := range []time.Duration{0, time.Millisecond, 5 * time.Millisecond} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for !stop.Load() {
					sent.Add(1)
					if err := do(); err != nil {
						select {
						case errs <- name + ": " + err.Error():
						default:
						}
					}
					time.Sleep(pause)
				}
			}()
		}
	}
	for i := range 6 {
		time.Sleep(100 * time.Millisecond)
		if i%2 == 0 {
			app.BackendDial = next
		} else {
			app.BackendDial = old
		}
		r.apply(app)
	}
	time.Sleep(100 * time.Millisecond)
	stop.Store(true)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Errorf("request on a reused connection failed during reload: %s", e)
	}
	if sent.Load() == 0 {
		t.Fatal("client sent nothing")
	}
}
