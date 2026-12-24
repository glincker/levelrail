//go:build windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/glincker/levelrail/internal/localmode"
)

const envTreeRole = "TEST_DEV_TREE_ROLE"

// TestDevTreeHelper is not a test: it is the supervisor and control plane stand-in.
func TestDevTreeHelper(t *testing.T) {
	switch os.Getenv(envTreeRole) {
	case "supervisor":
		c := exec.Command(os.Args[0], "-test.run=^TestDevTreeHelper$") //nolint:gosec // this test binary
		c.Env = append(os.Environ(), envTreeRole+"=child")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		if err := superviseChild(c.Process.Pid); err != nil {
			t.Fatal(err)
		}
		fmt.Println("child", c.Process.Pid)
		time.Sleep(time.Minute)
	case "child":
		time.Sleep(time.Minute)
	}
}

func TestKilledSupervisorTakesChildWithIt(t *testing.T) {
	sup := exec.Command(os.Args[0], "-test.run=^TestDevTreeHelper$") //nolint:gosec // this test binary
	sup.Env = append(os.Environ(), envTreeRole+"=supervisor")
	out, err := sup.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := sup.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Process.Kill(); _ = sup.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(line), "child "))
	if err != nil {
		t.Fatalf("helper said %q", line)
	}
	if !processAlive(sup.Process.Pid) || !processAlive(child) {
		t.Fatal("helpers must read as alive")
	}
	h, ok := runningProcess(child)
	if !ok {
		t.Fatal("open child")
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := sup.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if ev, err := windows.WaitForSingleObject(h, 10_000); err != nil || ev != windows.WAIT_OBJECT_0 {
		t.Fatalf("child %d survived its supervisor: %d %v", child, ev, err)
	}
}

func TestSupervisorAliveRejectsReusedPID(t *testing.T) {
	self := os.Getpid()
	if !supervisorAlive(localmode.State{PID: self, Started: time.Now()}) {
		t.Fatal("this process must read as alive")
	}
	// A process created after the state was written cannot be the one that wrote it.
	if supervisorAlive(localmode.State{PID: self, Started: time.Now().Add(-24 * time.Hour)}) {
		t.Fatal("a reused pid must not read as the supervisor")
	}
}
