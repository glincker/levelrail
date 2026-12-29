package api

import (
	"errors"
	"testing"
	"time"
)

func TestFlightRecorderOffByDefault(t *testing.T) {
	var f flightRecorder
	f.sync()
	f.capture()
	if f.running.Load() || f.snapshot() != nil {
		t.Fatal("recorder ran without being enabled")
	}
}

func TestFlightRecorderSavesAndClears(t *testing.T) {
	cfg := flightConfig{enabled: true, maxBytes: 16 << 20, minInterval: time.Hour}
	f := flightRecorder{config: func() flightConfig { return cfg }}
	f.sync()
	if !f.running.Load() {
		t.Skip("another flight recorder is active in this process")
	}
	t.Cleanup(func() {
		cfg = flightConfig{}
		f.sync()
	})
	f.save()
	if len(f.snapshot()) == 0 {
		t.Fatal("no snapshot saved")
	}
	cfg.maxBytes = 32 << 20
	f.sync()
	if !f.running.Load() || f.maxBytes != cfg.maxBytes || f.snapshot() == nil {
		t.Fatal("a new cap must restart the recorder and keep the snapshot")
	}
	cfg = flightConfig{}
	f.sync()
	if f.running.Load() || f.snapshot() != nil {
		t.Fatal("disabling must stop the recorder and drop the snapshot")
	}
}

func TestCappedBufferRefusesOverLimit(t *testing.T) {
	b := &cappedBuffer{limit: 4}
	if _, err := b.Write([]byte("abcd")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("e")); !errors.Is(err, errTraceTooLarge) {
		t.Fatalf("err = %v", err)
	}
}
