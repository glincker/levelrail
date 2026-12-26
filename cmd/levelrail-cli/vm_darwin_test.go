//go:build darwin

package main

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestVMInterruptLimactlOwnProcessGroup(t *testing.T) {
	r := limactlRunner{bin: "/bin/sh", home: t.TempDir()}
	args := []string{"-c", "ps -o pgid= -p $$"}
	ran, err := r.Run(context.Background(), args...)
	if err != nil {
		t.Fatal(err)
	}
	var streamed bytes.Buffer
	if err := r.Stream(context.Background(), &streamed, args...); err != nil {
		t.Fatal(err)
	}
	for _, got := range []string{string(ran), streamed.String()} {
		if pgid, err := strconv.Atoi(strings.TrimSpace(got)); err != nil || pgid == syscall.Getpgrp() {
			t.Errorf("limactl shares the terminal's process group: %q %v", got, err)
		}
	}
}
