package nlquery

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/ai"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/store"
)

type fakeStore struct{ enabled bool }

func (f fakeStore) GetDatabaseAsk(_ context.Context, name string) (store.DatabaseAsk, error) {
	return store.DatabaseAsk{DatabaseName: name, Enabled: f.enabled}, nil
}

func (fakeStore) SetDatabaseAsk(context.Context, store.DatabaseAsk) error { return nil }

type fakeProvider struct {
	reply string
	err   error
	calls int
	sent  string
}

func (p *fakeProvider) Configured(context.Context) (bool, error) { return true, nil }
func (p *fakeProvider) Chain(context.Context) (ai.Provider, error) {
	return p, nil
}

func (p *fakeProvider) Complete(_ context.Context, req ai.ChatRequest, _ ai.TextDeltaFunc) (ai.TurnResult, error) {
	p.calls++
	p.sent = req.System + req.Messages[0].Content[0].Text
	return ai.TurnResult{Text: p.reply}, p.err
}

const marker = "MARKER-row-data"

func testSchema(context.Context) ([]dbviewer.SchemaNode, error) {
	return []dbviewer.SchemaNode{{Name: "public", Tables: []dbviewer.Table{{
		Name: "orders",
		Columns: []dbviewer.Column{
			{Name: "id", Type: "bigint", Default: "'" + marker + "'"},
			{Name: "state", Type: "enum('" + marker + "','paid')"},
			{Name: "password_hash", Type: "text"},
		},
		Indexes: []dbviewer.Index{{Name: "i", Definition: "WHERE state = '" + marker + "'"}},
	}}}}, nil
}

func ask(t *testing.T, instance, database bool, p *fakeProvider) Answer {
	t.Helper()
	settings := func(context.Context) Settings {
		return Settings{Enabled: instance, MaxTables: 10, MaxColumns: 100, MaxQuestionChars: 100}
	}
	svc := New(fakeStore{enabled: database}, p, settings, "test", nil)
	ans, err := svc.Ask(context.Background(), Request{
		Database: "shop", Question: "how many orders", Dialect: dbviewer.DialectPostgres, Schema: testSchema,
	})
	if err != nil {
		t.Fatal(err)
	}
	return ans
}

func TestAskSendsNamesAndTypesOnly(t *testing.T) {
	p := &fakeProvider{reply: "```sql\nSELECT count(*) FROM public.orders;\n```"}
	ans := ask(t, true, true, p)
	if ans.Reason != core.DatabaseAskRun || ans.SQL != "SELECT count(*) FROM public.orders" {
		t.Fatalf("answer = %+v", ans)
	}
	if strings.Contains(p.sent, marker) {
		t.Fatalf("a default, enum value or index definition reached the provider:\n%s", p.sent)
	}
	for _, want := range []string{"public.orders", "state enum", "password_hash text", "how many orders"} {
		if !strings.Contains(p.sent, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p.sent)
		}
	}
}

func TestAskReturnsNoSQLUnlessReadOnlyStatement(t *testing.T) {
	replies := map[string]string{
		"write":         "DELETE FROM orders",
		"two":           "SELECT 1; DROP TABLE orders",
		"after comment": "SELECT 1; -- ok\nDELETE FROM orders",
		"cte write":     "WITH x AS (DELETE FROM orders RETURNING *) SELECT * FROM x",
		"two blocks":    "```sql\nSELECT 1\n```\n```sql\nSELECT 2\n```",
		"cannot":        "CANNOT",
		"prose":         "Sure, here is your query: SELECT 1",
	}
	for name, reply := range replies {
		if ans := ask(t, true, true, &fakeProvider{reply: reply}); ans.SQL != "" || ans.Reason == core.DatabaseAskRun {
			t.Errorf("%s: answer = %+v, want no SQL", name, ans)
		}
	}
}

func TestAskMakesNoCallWhenEitherSwitchIsOff(t *testing.T) {
	for name, sw := range map[string][2]bool{"instance": {false, true}, "database": {true, false}} {
		p := &fakeProvider{reply: "SELECT 1"}
		if ans := ask(t, sw[0], sw[1], p); p.calls != 0 || ans.SQL != "" {
			t.Errorf("%s off: calls = %d, answer = %+v", name, p.calls, ans)
		}
	}
}

func TestAskProviderErrorShowsOnlyTheDescribedMessage(t *testing.T) {
	err := errors.New("dial https://key:" + marker + "@provider.example")
	ans := ask(t, true, true, &fakeProvider{err: err})
	if ans.Reason != ReasonProviderError || ans.Message != ai.DescribeError(err).Message || strings.Contains(ans.Message, marker) {
		t.Fatalf("answer = %+v", ans)
	}
}
