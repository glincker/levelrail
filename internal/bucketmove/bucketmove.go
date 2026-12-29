// Package bucketmove plans and runs a copy between two object stores and
// checks what arrived. It never deletes anything on either side.
package bucketmove

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"slices"
	"sync"
	"time"
)

// Object is what a listing says about one key.
type Object struct {
	Size     int64
	Modified time.Time
}

// Store is one side of a copy. Read and Write must be safe for concurrent use
// on different keys when Options.Workers is above one.
type Store interface {
	// List returns every object, or an error: a cut listing would make the plan wrong.
	List(ctx context.Context) (map[string]Object, error)
	Read(ctx context.Context, key string, w io.Writer) error
	Write(ctx context.Context, key string, r io.Reader, size int64) error
}

// Plan sorts the source keys by what the target already holds.
type Plan struct {
	Missing  []string `json:"missing"`
	DiffSize []string `json:"different_size"`
	SameSize []string `json:"same_size"`

	source map[string]Object
	target map[string]Object
}

// MakePlan compares the two listings. Keys only in the target are left alone.
func MakePlan(ctx context.Context, src, dst Store) (Plan, error) {
	// ref: 6622771ff205
	p := Plan{Missing: []string{}, DiffSize: []string{}, SameSize: []string{}}
	var err error
	if p.source, err = src.List(ctx); err != nil {
		return Plan{}, fmt.Errorf("list the source: %w", err)
	}
	if p.target, err = dst.List(ctx); err != nil {
		return Plan{}, fmt.Errorf("list the target: %w", err)
	}
	for _, key := range slices.Sorted(maps.Keys(p.source)) {
		have, ok := p.target[key]
		switch {
		case !ok:
			p.Missing = append(p.Missing, key)
		case have.Size != p.source[key].Size:
			p.DiffSize = append(p.DiffSize, key)
		default:
			p.SameSize = append(p.SameSize, key)
		}
	}
	return p, nil
}

// Options controls Run.
type Options struct {
	// Overwrite allows replacing target objects. The caller must have confirmed it.
	Overwrite bool
	// SizeOnly trusts equal sizes instead of reading both sides for a checksum.
	SizeOnly bool
	// MaxCompareBytes bounds the checksum reads of equal sized objects; the
	// ones past it are trusted by size. 0 means no bound.
	MaxCompareBytes int64
	// Workers is how many objects are handled at once. Below 2 means one at a time.
	Workers int
}

// Issue is one key that is not proven to match, with why.
type Issue struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// Report says, for every source key, what is now known about the target.
type Report struct {
	Copied   []string `json:"copied"`
	Verified []string `json:"verified"`
	SizeOnly []string `json:"size_only"`
	Missing  []Issue  `json:"missing"`
	Differ   []Issue  `json:"different"`
	Bytes    int64    `json:"bytes"`
}

// Complete is true when nothing is missing or different.
func (r Report) Complete() bool { return len(r.Missing) == 0 && len(r.Differ) == 0 }

// Run copies what the plan allows and then checks it. Running again resumes:
// keys that already match are only checked.
func Run(ctx context.Context, src, dst Store, p Plan, o Options) (Report, error) {
	r := Report{Copied: []string{}, Verified: []string{}, SizeOnly: []string{}, Missing: []Issue{}, Differ: []Issue{}}
	// Listed again so an object that appeared or changed since the plan is not replaced.
	now, err := dst.List(ctx)
	if err != nil {
		return r, fmt.Errorf("list the target: %w", err)
	}
	unchanged := func(key string) bool {
		a, had := p.target[key]
		b, has := now[key]
		return had == has && a.Size == b.Size && a.Modified.Equal(b.Modified)
	}
	put := func(r *Report, key string) {
		if !unchanged(key) {
			r.Differ = append(r.Differ, Issue{key, "changed in the target since the plan, not overwritten"})
			return
		}
		size := p.source[key].Size
		want, err := copyObject(ctx, src, dst, key, size)
		if err != nil {
			r.Missing = append(r.Missing, Issue{key, err.Error()})
			return
		}
		r.Copied, r.Bytes = append(r.Copied, key), r.Bytes+size
		got, err := checksum(ctx, dst, key)
		switch {
		case err != nil:
			r.Differ = append(r.Differ, Issue{key, "copied but could not be read back: " + err.Error()})
		case got != want:
			r.Differ = append(r.Differ, Issue{key, "checksum differs after the copy"})
		default:
			r.Verified = append(r.Verified, key)
		}
	}
	steps := make([]func(*Report), 0, len(p.Missing)+len(p.DiffSize)+len(p.SameSize))
	for _, key := range p.Missing {
		steps = append(steps, func(r *Report) { put(r, key) })
	}
	for _, key := range p.DiffSize {
		steps = append(steps, func(r *Report) {
			if !o.Overwrite {
				r.Differ = append(r.Differ, Issue{key, "size differs, not overwritten"})
				return
			}
			put(r, key)
		})
	}
	// Decided in key order here so the bound does not depend on which worker is first.
	var compared int64
	for _, key := range p.SameSize {
		size := p.source[key].Size
		if o.SizeOnly || (o.MaxCompareBytes > 0 && compared+size > o.MaxCompareBytes) {
			steps = append(steps, func(r *Report) { r.SizeOnly = append(r.SizeOnly, key) })
			continue
		}
		compared += size
		steps = append(steps, func(r *Report) {
			a, aerr := checksum(ctx, src, key)
			b, berr := checksum(ctx, dst, key)
			switch {
			case aerr != nil || berr != nil:
				r.Differ = append(r.Differ, Issue{key, "could not be compared: " + errors.Join(aerr, berr).Error()})
			case a == b:
				r.Verified = append(r.Verified, key)
			case o.Overwrite:
				put(r, key)
			default:
				r.Differ = append(r.Differ, Issue{key, "content differs, not overwritten"})
			}
		})
	}
	parts, err := runSteps(ctx, steps, o.Workers)
	for _, part := range parts {
		r.add(part)
	}
	return r, err
}

// runSteps runs the steps with at most workers at once and returns one report
// per step, in step order. No step starts after ctx is done; it waits for the
// started ones and returns the context error.
func runSteps(ctx context.Context, steps []func(*Report), workers int) ([]Report, error) {
	parts := make([]Report, len(steps))
	slots := make(chan struct{}, max(workers, 1))
	var wg sync.WaitGroup
	defer wg.Wait()
	for i, step := range steps {
		slots <- struct{}{}
		if err := ctx.Err(); err != nil {
			wg.Wait()
			return parts, err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			step(&parts[i])
		}()
	}
	wg.Wait()
	return parts, nil
}

func (r *Report) add(o Report) {
	r.Copied = append(r.Copied, o.Copied...)
	r.Verified = append(r.Verified, o.Verified...)
	r.SizeOnly = append(r.SizeOnly, o.SizeOnly...)
	r.Missing = append(r.Missing, o.Missing...)
	r.Differ = append(r.Differ, o.Differ...)
	r.Bytes += o.Bytes
}

type digest [sha256.Size]byte

func sum(h hash.Hash) (d digest) {
	copy(d[:], h.Sum(nil))
	return d
}

func checksum(ctx context.Context, s Store, key string) (digest, error) {
	h := sha256.New()
	if err := s.Read(ctx, key, h); err != nil {
		return digest{}, err
	}
	return sum(h), nil
}

// copyObject streams one object and returns the checksum of the bytes read.
func copyObject(ctx context.Context, src, dst Store, key string, size int64) (digest, error) {
	pr, pw := io.Pipe()
	h := sha256.New()
	read := make(chan error, 1)
	go func() {
		err := src.Read(ctx, key, io.MultiWriter(pw, h))
		// A failed read must fail the upload, never end it as a short object.
		_ = pw.CloseWithError(err)
		read <- err
	}()
	werr := dst.Write(ctx, key, pr, size)
	// Unblocks the reader when the upload stopped early.
	_ = pr.CloseWithError(io.ErrClosedPipe)
	rerr := <-read
	if werr != nil {
		return digest{}, fmt.Errorf("write: %w", werr)
	}
	if rerr != nil {
		return digest{}, fmt.Errorf("read: %w", rerr)
	}
	return sum(h), nil
}
