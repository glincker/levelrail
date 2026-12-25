package mox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/mail"
)

func TestQueueActorNeverSendsAnEmptyFilter(t *testing.T) {
	sent := map[string]string{}
	f := &fake{handler: func(fn string, p []json.RawMessage) (any, *rpcError) {
		if len(p) > 0 {
			sent[fn] = string(p[0])
		}
		return 2, nil
	}}
	c := newClient(t, f)
	ctx := context.Background()
	if _, err := c.RetryMessages(ctx, nil); !errors.Is(err, mail.ErrInvalid) {
		t.Errorf("retry without ids = %v, want ErrInvalid", err)
	}
	if _, err := c.FailMessages(ctx, []int64{}); !errors.Is(err, mail.ErrInvalid) {
		t.Errorf("fail without ids = %v, want ErrInvalid", err)
	}
	if _, err := c.QueueEntries(ctx, nil); !errors.Is(err, mail.ErrInvalid) {
		t.Errorf("entries without ids = %v, want ErrInvalid", err)
	}
	if len(sent) != 0 {
		t.Fatalf("an empty filter means the whole queue, yet it was sent: %v", sent)
	}
	if n, err := c.RetryMessages(ctx, []int64{7, 8}); err != nil || n != 2 {
		t.Fatalf("retry = %d %v", n, err)
	}
	if got := sent["QueueNextAttemptSet"]; !strings.Contains(got, `"IDs":[7,8]`) || !strings.Contains(got, `"Hold":false`) {
		t.Errorf("retry filter = %s, want the ids and only mail that is not on hold", got)
	}
	if n, err := c.FailMessages(ctx, []int64{9}); err != nil || n != 2 {
		t.Fatalf("fail = %d %v", n, err)
	}
	if got := sent["QueueFail"]; !strings.Contains(got, `"IDs":[9]`) {
		t.Errorf("fail filter = %s", got)
	}
}
