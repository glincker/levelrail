package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpWords_Search(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run("lr", []string{"help", "roll", "back"}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "rollback") {
		t.Errorf("search output = %q", out.String())
	}
	out.Reset()
	if code := run("lr", []string{"help", "setup"}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out.String(), "setup status") {
		t.Errorf("known verb must print its own help, got %q", out.String())
	}
}

func TestHelpWords_InviteShowsTeamInviteFirst(t *testing.T) {
	for _, words := range [][]string{{"invite"}, {"invite", "a", "teammate"}} {
		var out, errb bytes.Buffer
		if code := run("lr", append([]string{"help"}, words...), &out, &errb, envMap()); code != exitOK {
			t.Fatalf("help %v: exit = %d", words, code)
		}
		if !strings.HasPrefix(out.String(), "lr teams invites create ") {
			t.Errorf("help %v = %q", words, out.String())
		}
	}
}

func TestHelpTopics(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run("lr", []string{"help", "topics"}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	list := out.String()
	for _, topic := range helpTopics {
		if isKnownVerb(topic.name) {
			t.Errorf("topic %q hides a command", topic.name)
		}
		if !strings.Contains(list, "help "+topic.name) {
			t.Errorf("topic list lacks %q", topic.name)
		}
		out.Reset()
		if code := run("lr", []string{"help", topic.name}, &out, &errb, envMap()); code != exitOK || !strings.Contains(out.String(), "  lr ") {
			t.Errorf("help %s: code=%d output=%q", topic.name, code, out.String())
		}
	}
}
