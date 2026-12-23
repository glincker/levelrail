package nodemove

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Progress is how far a running volume copy has got. TotalBytes and SecondsLeft are zero when unknown.
type Progress struct {
	BytesCopied int64
	TotalBytes  int64
	SecondsLeft int64
}

// VolumeSizer is an optional Executor capability. ok is false unless every volume's size is known.
type VolumeSizer interface {
	VolumeSizes(ctx context.Context, nodeID string, volumes []string) (total int64, ok bool)
}

type meter struct {
	started       time.Time
	copied, total atomic.Int64
}

type meterKey struct{}

// ByteCounter returns where a copy under ctx reports the bytes it has read, or nil.
func ByteCounter(ctx context.Context) func(int) {
	// ref: 8d0c50dbd819
	mt, ok := ctx.Value(meterKey{}).(*meter)
	if !ok {
		return nil
	}
	return func(n int) { mt.copied.Add(int64(n)) }
}

// Progress reports the volume copy of move id, only while one is running in this process.
func (r *Runner) Progress(id string) (Progress, bool) {
	v, ok := r.meters.Load(id)
	if !ok {
		return Progress{}, false
	}
	mt := v.(*meter)
	p := Progress{BytesCopied: mt.copied.Load()}
	// The stream carries tar headers, so it can pass the size on disk; the total is then not usable.
	if total := mt.total.Load(); total > 0 && p.BytesCopied <= total {
		p.TotalBytes = total
		if elapsed := r.now().Sub(mt.started).Seconds(); elapsed > 0 && p.BytesCopied > 0 {
			p.SecondsLeft = int64(elapsed * float64(total-p.BytesCopied) / float64(p.BytesCopied))
		}
	}
	return p, true
}

// measure meters m's copy. Sizing runs beside it, so a slow or failing lookup never delays or fails a move.
func (r *Runner) measure(ctx context.Context, m *store.NodeMove) (context.Context, func()) {
	mt := &meter{started: r.now()}
	r.meters.Store(m.ID, mt)
	sizeCtx, stop := context.WithCancel(ctx)
	if s, ok := r.exec.(VolumeSizer); ok {
		from, volumes := m.FromNodeID, append([]string(nil), m.Volumes...)
		go func() {
			if total, known := s.VolumeSizes(sizeCtx, from, volumes); known {
				mt.total.Store(total)
			}
		}()
	}
	return context.WithValue(ctx, meterKey{}, mt), func() {
		stop()
		r.meters.Delete(m.ID)
	}
}
