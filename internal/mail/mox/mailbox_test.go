package mox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/mail"
)

func TestMailboxOps(t *testing.T) {
	var calls []string
	f := &fake{handler: func(fn string, _ []json.RawMessage) (any, *rpcError) {
		calls = append(calls, fn)
		switch fn {
		case "Account":
			return []any{map[string]any{"LoginDisabled": "x", "Destinations": map[string]any{"jo@example.test": map[string]any{}}}, 42}, nil
		case "DomainLocalparts":
			return []any{map[string]string{"jo": "jo"}, map[string]any{"team": map[string]any{"Addresses": []string{"jo@example.test"}}}}, nil
		case "QueueList":
			return []map[string]any{{"ID": 7, "SenderAccount": "jo", "RecipientDomainStr": "far.test", "Attempts": 2, "Subject": "secret plans", "MessageID": "<m@x>",
				"Results": []map[string]any{{"Success": false, "Error": "450 try later"}}}}, nil
		case "QueueHoldSet":
			return 1, nil
		case "SetPassword":
			return nil, &rpcError{Code: "user:error", Message: "bad password"}
		}
		return nil, nil
	}}
	c := newClient(t, f)
	ctx := context.Background()
	d, err := c.AccountDetail(ctx, "jo")
	if err != nil || !d.LoginDisabled || d.DiskUsageBytes != 42 || len(d.Addresses) != 1 {
		t.Fatalf("detail %+v %v", d, err)
	}
	if err := mail.DeleteAccount(ctx, c, "jo", "jo", false); !errors.Is(err, mail.ErrHasMail) {
		t.Fatalf("delete with mail must be refused: %v", err)
	}
	if err := mail.DeleteAccount(ctx, c, "jo", "nope", true); !errors.Is(err, mail.ErrInvalid) {
		t.Fatalf("delete without typed confirm: %v", err)
	}
	al, err := c.Aliases(ctx, "example.test")
	if err != nil || len(al) != 1 || al[0].Address != "team@example.test" {
		t.Fatalf("aliases %+v %v", al, err)
	}
	q, err := c.QueueList(ctx, 10)
	if err != nil || len(q) != 1 || q[0].LastError != "450 try later" || q[0].RecipientDomain != "far.test" {
		t.Fatalf("queue %+v %v", q, err)
	}
	if b, _ := json.Marshal(q); strings.Contains(string(b), "secret plans") || strings.Contains(string(b), "<m@x>") {
		t.Fatalf("queue entry leaks message content: %s", b)
	}
	if _, err := c.HoldMessages(ctx, nil, true); !errors.Is(err, mail.ErrInvalid) {
		t.Fatalf("empty id list must not hold the whole queue: %v", err)
	}
	if n, err := c.HoldMessages(ctx, []int64{7}, true); err != nil || n != 1 {
		t.Fatalf("hold %d %v", n, err)
	}
	if err := mail.SuspendAccount(ctx, c, "jo"); err != nil {
		t.Fatal(err)
	}
	calls = nil
	if _, err := mail.CreateAccount(ctx, c, "Jo@Example.test", 0); err == nil {
		t.Fatal("a failed password set must fail the create")
	}
	if strings.Join(calls, ",") != "AccountAdd,AccountSettingsSave,SetPassword,AccountRemove" {
		t.Fatalf("create must roll back a half-made account, calls %v", calls)
	}
}
