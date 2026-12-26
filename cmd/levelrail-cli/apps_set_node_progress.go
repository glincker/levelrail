package main

import (
	"fmt"
	"io"
)

// moveProgress prints each step of a volume move once per status it reaches.
type moveProgress struct {
	out  io.Writer
	seen map[string]string
}

func newMoveProgress(out io.Writer) *moveProgress {
	// ref: 8f902911dc9a
	return &moveProgress{out: out, seen: map[string]string{}}
}

func (p *moveProgress) report(m appVolumeMoveResource) {
	for _, s := range m.Steps {
		if p.seen[s.Name] == s.Status {
			continue
		}
		p.seen[s.Name] = s.Status
		line := s.Name + ": " + s.Status
		if s.Error != "" {
			line += " (" + s.Error + ")"
		}
		_, _ = fmt.Fprintln(p.out, line)
	}
}

// printMoveRecovery names the two ways out of a failed volume move. An empty nodeID means this control plane.
func printMoveRecovery(out io.Writer, prog, name, nodeID string) {
	retry := prog + " apps set-node " + name + " " + nodeID + " --with-volumes"
	if nodeID == "" {
		retry = prog + " apps clear-node " + name + " --with-volumes"
	}
	_, _ = fmt.Fprintf(out, "the data on the old server is kept\nto retry the move: %s\nto start the app again: %s apps start %s\n", retry, prog, name)
}
