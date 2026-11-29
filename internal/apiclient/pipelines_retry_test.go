package apiclient

import (
	"strings"
	"testing"
)

func TestReadPipelineEventsDecodesTypedAndPlain(t *testing.T) {
	stream := "id: 4\ndata: {\"id\":4,\"job\":\"b\",\"line\":\"hi\"}\n\n" +
		"event: stage\ndata: {\"job\":\"b\",\"status\":\"running\"}\n\n" +
		"event: unknown\ndata: {}\n\n" +
		"event: cache\ndata: {\"job\":\"b\",\"cache\":{\"state\":\"miss\"}}\n\n"
	var names []string
	err := readPipelineEvents(strings.NewReader(stream), func(ev PipelineStreamEvent) error {
		names = append(names, ev.Name)
		if ev.Name == "cache" && ev.Cache.Cache.State != "miss" {
			t.Errorf("cache state = %q", ev.Cache.Cache.State)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names, ","); got != ",stage,cache" {
		t.Fatalf("events = %q", got)
	}
}
