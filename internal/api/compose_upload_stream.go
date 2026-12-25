package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/kit/untrusted"
)

const ndjsonContentType = "application/x-ndjson"

// composeUploadEvent is one line of the stream. The last one has done set and
// carries the status and body a plain JSON caller would have received.
type composeUploadEvent struct {
	Log    string          `json:"log,omitempty"`
	Done   bool            `json:"done,omitempty"`
	Status int             `json:"status,omitempty"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// composeUploadStream keeps a long build's connection alive through proxies that cut idle ones.
type composeUploadStream struct {
	mu   sync.Mutex
	w    http.ResponseWriter
	enc  *json.Encoder
	stop chan struct{}
	idle sync.WaitGroup
}

func newComposeUploadStream(w http.ResponseWriter, beat time.Duration) *composeUploadStream {
	// ref: cd8b1453c821
	w.Header().Set("Content-Type", ndjsonContentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	s := &composeUploadStream{w: w, enc: json.NewEncoder(w), stop: make(chan struct{})}
	s.send(composeUploadEvent{})
	s.idle.Add(1)
	go func() {
		defer s.idle.Done()
		t := time.NewTicker(beat)
		defer t.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-t.C:
				s.send(composeUploadEvent{})
			}
		}
	}()
	return s
}

func (s *composeUploadStream) send(ev composeUploadEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.enc.Encode(ev) == nil {
		_ = http.NewResponseController(s.w).Flush()
	}
}

// log forwards one build event, masked like a stored deploy error.
func (s *composeUploadStream) log(ev build.ProgressEvent) {
	line := ev.Log
	if line == "" {
		line = ev.Step
	}
	if line = untrusted.Clean(secretmask.Mask(line)); line != "" {
		s.send(composeUploadEvent{Log: line})
	}
}

// finish sends rec as the last line and gives the audit log its real status.
func (s *composeUploadStream) finish(rec *httptest.ResponseRecorder) {
	close(s.stop)
	s.idle.Wait()
	body := json.RawMessage(rec.Body.Bytes())
	if !json.Valid(body) {
		body = nil
	}
	s.send(composeUploadEvent{Done: true, Status: rec.Code, Body: body})
	if sr, ok := s.w.(*statusRecorder); ok {
		sr.status = rec.Code
	}
}
