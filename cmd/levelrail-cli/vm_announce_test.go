package main

import (
	"io"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func TestOnlyALongSetupIsAnnounced(t *testing.T) {
	var said []string
	e := &vmEnv{announce: func(_ io.Writer, _ vmruntime.Lookup, title, _ string) { said = append(said, title) }}
	env := vmEnvMap(map[string]string{envVMNotifyAfter: "10s"})
	e.announceDone("init", false, nil, time.Second, io.Discard, env)
	e.announceDone("status", false, nil, time.Minute, io.Discard, env)
	e.announceDone("init", true, nil, time.Minute, io.Discard, env)
	e.announceDone("upgrade", false, nil, time.Minute, io.Discard, env)
	if len(said) != 1 {
		t.Fatalf("%v", said)
	}
}
