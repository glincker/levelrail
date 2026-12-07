package providerpool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/provision/hostingerfake"
)

type memKeyStore struct {
	mu    sync.Mutex
	pem   string
	saves int
}

func (m *memKeyStore) LoadKey(context.Context) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pem, m.pem != "", nil
}

func (m *memKeyStore) SaveKey(_ context.Context, p string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pem, m.saves = p, m.saves+1
	return nil
}

type adoptRig struct {
	ad       *Adopter
	fake     *hostingerfake.Server
	keys     *memKeyStore
	jobs     []ProvisionJob
	links    []AdoptLink
	audits   []string
	provErr  error
	keyOnVM  bool
	removeOn bool
	block    chan struct{}
	started  chan struct{}
}

func newAdoptRig(t *testing.T) *adoptRig {
	t.Helper()
	fake := hostingerfake.New()
	t.Cleanup(fake.Close)
	h := provision.NewHostinger(fake.URL, fake.Token)
	rig := &adoptRig{fake: fake, keys: &memKeyStore{}, removeOn: true}
	inv := NewInventory(Sources{
		Resolve: func(context.Context, string) (provision.InstanceManager, error) { return h, nil },
		Links:   func(context.Context, string) ([]Link, error) { return nil, nil },
		Nodes:   func(context.Context) ([]NodeAddr, error) { return nil, nil },
	}, Settings{Interval: func(context.Context) time.Duration { return time.Hour }})
	rig.ad = &Adopter{
		Inv:  inv,
		Keys: NewKeyring(rig.keys, "adopt"),
		Scan: func(context.Context, string, int) ([]HostKey, error) {
			return []HostKey{{Type: "ssh-ed25519", Fingerprint: "SHA256:trusted"}}, nil
		},
		Provision: func(ctx context.Context, job ProvisionJob) (ProvisionOutcome, error) {
			rig.jobs = append(rig.jobs, job)
			if rig.started != nil {
				close(rig.started)
			}
			fake.Mu.Lock()
			rig.keyOnVM = len(fake.VMs[0].Keys) == 1
			fake.Mu.Unlock()
			if rig.block != nil {
				select {
				case <-rig.block:
				case <-ctx.Done():
					return ProvisionOutcome{}, ctx.Err()
				}
			}
			if rig.provErr != nil {
				return ProvisionOutcome{ProvisionID: "sshp_1"}, rig.provErr
			}
			return ProvisionOutcome{ProvisionID: "sshp_1", NodeID: "n-" + job.Name}, nil
		},
		SaveLink: func(_ context.Context, l AdoptLink) error {
			rig.links = append(rig.links, l)
			return nil
		},
		Audit:     func(_ context.Context, s AuditStep) { rig.audits = append(rig.audits, s.Step) },
		RemoveKey: func(context.Context) bool { return rig.removeOn },
	}
	return rig
}

func (r *adoptRig) vmKeys() int {
	r.fake.Mu.Lock()
	defer r.fake.Mu.Unlock()
	return len(r.fake.VMs[0].Keys)
}

func adoptReq(hostKey string) AdoptRequest {
	return AdoptRequest{AccountID: "a1", Provider: "hostinger", MachineID: "101", HostKey: hostKey, ControlPlaneAddr: "cp.example.test:7000"}
}

func TestAdoptStopsAtPendingHostKey(t *testing.T) {
	rig := newAdoptRig(t)
	res, err := rig.ad.Adopt(context.Background(), adoptReq(""))
	if err != nil || res.Status != StatusPendingHostKey || len(res.HostKeys) != 1 {
		t.Fatalf("Adopt() = %+v, %v, want pending with one host key", res, err)
	}
	if rig.vmKeys() != 0 || len(rig.jobs) != 0 || len(rig.keys.pem) != 0 {
		t.Fatalf("pending run changed state: keys on vm %d, jobs %d, key minted %v", rig.vmKeys(), len(rig.jobs), rig.keys.pem != "")
	}
}

func TestAdoptHostKeyMismatchStops(t *testing.T) {
	rig := newAdoptRig(t)
	res, err := rig.ad.Adopt(context.Background(), adoptReq("SHA256:other"))
	if !errors.Is(err, ErrHostKeyMismatch) || res.Status != StatusFailed {
		t.Fatalf("Adopt() = %+v, %v, want mismatch", res, err)
	}
	if rig.vmKeys() != 0 || len(rig.jobs) != 0 || len(rig.links) != 0 {
		t.Fatal("a mismatch must not install a key, provision or link")
	}
}

func TestAdoptSuccessRemovesKeyAndLinks(t *testing.T) {
	rig := newAdoptRig(t)
	res, err := rig.ad.Adopt(context.Background(), adoptReq("SHA256:trusted"))
	if err != nil || res.Status != StatusAdopted || res.NodeID != "n-vps-one" || !res.KeyAdded || !res.KeyRemoved {
		t.Fatalf("Adopt() = %+v, %v", res, err)
	}
	if !rig.keyOnVM {
		t.Fatal("the key must be on the machine while the install runs")
	}
	if rig.vmKeys() != 0 {
		t.Fatal("the key must be gone after success")
	}
	if len(rig.links) != 1 || rig.links[0].MachineID != "101" || rig.links[0].NodeID != "n-vps-one" {
		t.Fatalf("links = %+v", rig.links)
	}
	if len(rig.jobs) != 1 || !strings.Contains(rig.jobs[0].PrivateKey, "PRIVATE KEY") || rig.jobs[0].Username != "root" {
		t.Fatal("the install must get the private key in process")
	}
	body, _ := json.Marshal(res)
	if strings.Contains(string(body), "PRIVATE KEY") || strings.Contains(string(body), rig.jobs[0].PrivateKey) {
		t.Fatal("the result must never carry the private key")
	}
}

func TestAdoptKeptKeyWhenSettingOff(t *testing.T) {
	rig := newAdoptRig(t)
	rig.removeOn = false
	res, err := rig.ad.Adopt(context.Background(), adoptReq("SHA256:trusted"))
	if err != nil || res.KeyRemoved || rig.vmKeys() != 1 {
		t.Fatalf("Adopt() = %+v, %v, keys on vm %d, want the key kept", res, err, rig.vmKeys())
	}
}

func TestAdoptFailureLeavesNextStepAndNoLink(t *testing.T) {
	rig := newAdoptRig(t)
	rig.provErr = errors.New("docker is missing")
	res, err := rig.ad.Adopt(context.Background(), adoptReq("SHA256:trusted"))
	if err == nil || res.Status != StatusFailed || res.NextStep == "" || res.ProvisionID != "sshp_1" {
		t.Fatalf("Adopt() = %+v, %v, want a failure with a next step", res, err)
	}
	if len(rig.links) != 0 {
		t.Fatal("a failed install must not link the machine")
	}
	if rig.vmKeys() != 0 {
		t.Fatal("the key must not stay on the machine after a failure")
	}
}

func TestAdoptRefusesStoppedMachine(t *testing.T) {
	rig := newAdoptRig(t)
	req := adoptReq("SHA256:trusted")
	req.MachineID = "102"
	if _, err := rig.ad.Adopt(context.Background(), req); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("Adopt() error = %v, want ErrNotRunning", err)
	}
}

func TestAdoptKeyPairMintedOnce(t *testing.T) {
	rig := newAdoptRig(t)
	a, err := rig.ad.Keys.PublicKey(context.Background())
	b, _ := rig.ad.Keys.PublicKey(context.Background())
	if err != nil || a != b || rig.keys.saves != 1 || !strings.HasPrefix(a, "ssh-ed25519 ") {
		t.Fatalf("PublicKey() = %q, %q, saves %d, %v", a, b, rig.keys.saves, err)
	}
}

func waitJob(t *testing.T, q *Queue, id string, state string) Job {
	t.Helper()
	for range 400 {
		j, err := q.Get(id)
		if err == nil && j.State == state {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s never reached %s", id, state)
	return Job{}
}

func TestAdoptQueueRunsItemsInOrder(t *testing.T) {
	rig := newAdoptRig(t)
	q := NewQueue(rig.ad, nil)
	reqs := []AdoptRequest{adoptReq("SHA256:trusted"), adoptReq("")}
	reqs[1].MachineID = "102"
	job, err := q.Submit(context.Background(), "a1", reqs)
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, q, job.ID, JobDone)
	if done.Items[0].State != StatusAdopted || done.Items[1].State != StatusFailed {
		t.Fatalf("items = %+v, want adopted then failed (stopped machine)", done.Items)
	}
}

func TestAdoptQueueCancelAbortsRunningItem(t *testing.T) {
	rig := newAdoptRig(t)
	rig.block, rig.started = make(chan struct{}), make(chan struct{})
	q := NewQueue(rig.ad, nil)
	job, _ := q.Submit(context.Background(), "a1", []AdoptRequest{adoptReq("SHA256:trusted")})
	<-rig.started
	if _, err := q.Cancel(job.ID); err != nil {
		t.Fatal(err)
	}
	got := waitJob(t, q, job.ID, JobCancelled)
	if got.Items[0].State != StatusCancelled || len(rig.links) != 0 {
		t.Fatalf("items = %+v, links %d, want cancelled and no link", got.Items, len(rig.links))
	}
	if rig.vmKeys() != 0 {
		t.Fatal("a cancelled run must still remove the key it added")
	}
}

func TestAdoptSavesLinkWhenCancelledAfterInstall(t *testing.T) {
	rig := newAdoptRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	inner := rig.ad.Provision
	rig.ad.Provision = func(c context.Context, job ProvisionJob) (ProvisionOutcome, error) {
		out, err := inner(c, job)
		cancel()
		return out, err
	}
	var linkCtxErr error
	rig.ad.SaveLink = func(c context.Context, l AdoptLink) error {
		linkCtxErr = c.Err()
		rig.links = append(rig.links, l)
		return nil
	}
	if _, err := rig.ad.Adopt(ctx, adoptReq("SHA256:trusted")); err != nil {
		t.Fatalf("Adopt() = %v", err)
	}
	if linkCtxErr != nil || len(rig.links) != 1 {
		t.Fatalf("the link must be saved on a live context, ctx err %v, links %d", linkCtxErr, len(rig.links))
	}
}
