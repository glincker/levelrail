package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWithAppPin(t *testing.T) {
	doc, changed, err := withAppPin(json.RawMessage(`{"v":1,"navPins":["a"]}`), "web", true)
	if err != nil || !changed || !strings.Contains(string(doc), `"navPins":["a"]`) || !strings.Contains(string(doc), "/apps/web") {
		t.Fatalf("pin = %s, %v, %v", doc, changed, err)
	}
	doc, changed, err = withAppPin(doc, "web", false)
	if err != nil || !changed || strings.Contains(string(doc), "/apps/web") {
		t.Fatalf("unpin = %s, %v, %v", doc, changed, err)
	}
}
