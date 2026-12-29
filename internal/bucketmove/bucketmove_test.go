package bucketmove

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	data    map[string]string
	failPut map[string]bool
	corrupt bool
}

func (f *fakeStore) List(context.Context) (map[string]Object, error) {
	out := map[string]Object{}
	for k, v := range f.data {
		out[k] = Object{Size: int64(len(v))}
	}
	return out, nil
}

func (f *fakeStore) Read(_ context.Context, key string, w io.Writer) error {
	_, err := io.WriteString(w, f.data[key])
	return err
}

func (f *fakeStore) Write(_ context.Context, key string, r io.Reader, _ int64) error {
	if f.failPut[key] {
		return errors.New("refused")
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if f.corrupt && len(b) > 0 {
		b[0] ^= 1
	}
	f.data[key] = string(b)
	return nil
}

func run(t *testing.T, src, dst *fakeStore, o Options) Report {
	t.Helper()
	p, err := MakePlan(context.Background(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Run(context.Background(), src, dst, p, o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestResumeAfterFailure(t *testing.T) {
	src := &fakeStore{data: map[string]string{"a": "one", "b": "two"}}
	dst := &fakeStore{data: map[string]string{}, failPut: map[string]bool{"b": true}}
	if r := run(t, src, dst, Options{}); r.Complete() || len(r.Copied) != 1 || len(r.Missing) != 1 {
		t.Fatalf("first run = %+v", r)
	}
	dst.failPut = nil
	if r := run(t, src, dst, Options{}); !r.Complete() || len(r.Copied) != 1 || r.Copied[0] != "b" || len(r.Verified) != 2 {
		t.Fatalf("second run = %+v", r)
	}
}

func TestMismatchIsNotOverwrittenWithoutConsent(t *testing.T) {
	src := &fakeStore{data: map[string]string{"size": "longer", "same": "abc"}}
	dst := &fakeStore{data: map[string]string{"size": "x", "same": "abd", "extra": "keep"}}
	r := run(t, src, dst, Options{})
	if len(r.Differ) != 2 || dst.data["size"] != "x" || dst.data["same"] != "abd" {
		t.Fatalf("report = %+v, target %v", r, dst.data)
	}
	r = run(t, src, dst, Options{Overwrite: true})
	if !r.Complete() || dst.data["size"] != "longer" || dst.data["same"] != "abc" || dst.data["extra"] != "keep" {
		t.Fatalf("overwrite report = %+v, target %v", r, dst.data)
	}
}

func TestCorruptedCopyIsReported(t *testing.T) {
	src := &fakeStore{data: map[string]string{"a": "one"}}
	dst := &fakeStore{data: map[string]string{}, corrupt: true}
	if r := run(t, src, dst, Options{}); r.Complete() || len(r.Verified) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

func TestCompareBytesPastTheCapAreTrustedBySize(t *testing.T) {
	src := &fakeStore{data: map[string]string{"a": "abc", "b": "def"}}
	dst := &fakeStore{data: map[string]string{"a": "abc", "b": "xyz"}}
	r := run(t, src, dst, Options{Overwrite: true, MaxCompareBytes: 5})
	if len(r.Verified) != 1 || len(r.SizeOnly) != 1 || r.SizeOnly[0] != "b" || dst.data["b"] != "xyz" {
		t.Fatalf("report = %+v, target %v", r, dst.data)
	}
}

// gateStore holds every write until want of them are in flight.
type gateStore struct {
	mu      sync.Mutex
	in      fakeStore
	waiting int
	want    int
	open    chan struct{}
}

func (g *gateStore) List(ctx context.Context) (map[string]Object, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.in.List(ctx)
}

func (g *gateStore) Read(ctx context.Context, key string, w io.Writer) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.in.Read(ctx, key, w)
}

func (g *gateStore) Write(ctx context.Context, key string, r io.Reader, size int64) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	g.mu.Lock()
	if g.waiting++; g.waiting == g.want {
		close(g.open)
	}
	g.mu.Unlock()
	select {
	case <-g.open:
	case <-time.After(5 * time.Second):
		return errors.New("writes did not run together")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.in.Write(ctx, key, bytes.NewReader(b), size)
}

func TestWorkersCopyTogetherAndKeepKeyOrder(t *testing.T) {
	src := &fakeStore{data: map[string]string{"a": "1", "b": "2", "c": "3", "d": "4"}}
	dst := &gateStore{in: fakeStore{data: map[string]string{}}, want: 4, open: make(chan struct{})}
	p, err := MakePlan(context.Background(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Run(context.Background(), src, dst, p, Options{Workers: 4})
	if err != nil || !r.Complete() {
		t.Fatalf("report = %+v, %v", r, err)
	}
	if want := []string{"a", "b", "c", "d"}; !slices.Equal(r.Copied, want) || !slices.Equal(r.Verified, want) {
		t.Fatalf("order = %v %v", r.Copied, r.Verified)
	}
}

func TestCancelledRunStartsNothingAndReturnsTheError(t *testing.T) {
	src := &fakeStore{data: map[string]string{"a": "1", "b": "2"}}
	dst := &fakeStore{data: map[string]string{}}
	p, err := MakePlan(context.Background(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := Run(ctx, src, dst, p, Options{Workers: 4})
	if !errors.Is(err, context.Canceled) || len(r.Copied) != 0 || len(dst.data) != 0 {
		t.Fatalf("report = %+v, %v", r, err)
	}
}

// cancelOnWrite cancels the run while its first write is in flight.
type cancelOnWrite struct {
	*fakeStore
	cancel context.CancelFunc
}

func (c cancelOnWrite) Write(ctx context.Context, key string, r io.Reader, size int64) error {
	c.cancel()
	return c.fakeStore.Write(ctx, key, r, size)
}

func TestCancelMidRunKeepsStartedWorkAndStartsNoMore(t *testing.T) {
	src := &fakeStore{data: map[string]string{"a": "1", "b": "2", "c": "3"}}
	dst := &fakeStore{data: map[string]string{}}
	p, err := MakePlan(context.Background(), src, dst)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := Run(ctx, src, cancelOnWrite{dst, cancel}, p, Options{Workers: 1})
	if !errors.Is(err, context.Canceled) || !slices.Equal(r.Copied, []string{"a"}) || len(dst.data) != 1 {
		t.Fatalf("report = %+v, %v, target %v", r, err, dst.data)
	}
}
