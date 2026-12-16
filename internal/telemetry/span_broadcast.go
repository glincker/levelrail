package telemetry

import "sync"

// spanSubBuffer bounds each subscriber so a slow exporter cannot stall span ingest.
const spanSubBuffer = 1024

// SpanBroadcaster fans freshly stored spans out to live subscribers such as
// trace exporters. Delivery is best effort: a full subscriber skips a batch.
type SpanBroadcaster struct {
	mu   sync.Mutex
	subs []chan []Span
}

// NewSpanBroadcaster builds an empty SpanBroadcaster.
func NewSpanBroadcaster() *SpanBroadcaster { return &SpanBroadcaster{} }

// Publish hands a stored batch to every subscriber without blocking.
func (b *SpanBroadcaster) Publish(spans []Span) {
	// ref: 78e6c8ac1403
	if b == nil || len(spans) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range b.subs {
		select {
		case ch <- spans:
		default:
		}
	}
}

// Subscribe returns a channel of span batches and a function that ends it.
func (b *SpanBroadcaster) Subscribe() (<-chan []Span, func()) {
	ch := make(chan []Span, spanSubBuffer)
	b.mu.Lock()
	b.subs = append(b.subs, ch)
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for i, c := range b.subs {
			if c == ch {
				b.subs = append(b.subs[:i], b.subs[i+1:]...)
				close(ch)
				return
			}
		}
	}
}
