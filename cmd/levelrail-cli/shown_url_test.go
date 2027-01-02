package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestLoginHintsHideUserinfo(t *testing.T) {
	login := url.UserPassword("admin", "s3cret").String()
	raw := "https://" + login + "@deploy.example.com"
	_, unreachable := checkIsLevelrail("cli", "http://"+login+"@127.0.0.1:1")
	if unreachable == nil {
		t.Fatal("want an error for an unreachable server")
	}
	mismatch := apiclient.PointerMismatch{Profile: "work", PointerURL: raw, SavedURL: raw}
	for name, got := range map[string]string{
		"login fix":   loginFix("cli", "work", raw),
		"next step":   nextStepLine("cli", "work", raw),
		"unreachable": unreachable.Error(),
		"mismatch":    mismatch.Error(),
		"unreadable":  loginFix("cli", "work", login+"@deploy.example.com"),
	} {
		if strings.Contains(got, "s3cret") || strings.Contains(got, "admin") {
			t.Errorf("%s prints the login: %q", name, got)
		}
	}
}
