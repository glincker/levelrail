package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWizardPrompterReasksBadDomainAndTakenName(t *testing.T) {
	var errb bytes.Buffer
	p := newWizardPrompter(strings.NewReader("not a domain\nhttps://App.example.com/x\nshop\nshop2\n"), &errb)
	domain, err := p.readDomain("Domain: ")
	if err != nil || domain != "app.example.com" {
		t.Fatalf("readDomain = %q, %v", domain, err)
	}
	name, err := p.readServiceName("Name: ", func(n string) bool { return n == "shop" })
	if err != nil || name != "shop2" {
		t.Fatalf("readServiceName = %q, %v", name, err)
	}
	if !strings.Contains(errb.String(), "forbidden character") || !strings.Contains(errb.String(), "already taken") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestScheduleNotePrintsTypedCron(t *testing.T) {
	value := "0 3 * * *"
	note, err := scheduleFromWords("cron", &value)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	note.printAt(&out, "", time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC))
	if want := "schedule: \"0 3 * * *\" (UTC), next run Wed 30 Dec 03:00\n"; out.String() != want {
		t.Errorf("print = %q, want %q", out.String(), want)
	}
}
