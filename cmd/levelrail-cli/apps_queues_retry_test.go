package main

import "testing"

func TestParseQueueRetry(t *testing.T) {
	o := parseQueueRetry("jb_1", "noise\nLR_QUEUE_RETRY {\"result\":\"done\",\"retried\":2,\"errors\":1,\"remaining\":4}\n")
	if o.Result != "done" || o.Retried != 2 || o.ok() || o.Remaining == nil || *o.Remaining != 4 {
		t.Errorf("parsed %+v", o)
	}
	if o := parseQueueRetry("jb_1", "node: not found"); o.Result != queueRetryUnknown || o.ok() {
		t.Errorf("no result line: %+v", o)
	}
}
