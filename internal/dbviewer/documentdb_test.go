package dbviewer

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func TestDocumentDBRunConnectsToTheGateway(t *testing.T) {
	t.Parallel()
	ex := &captureExec{}
	tgt := Target{Exec: ex, Dialect: DialectDocumentDB, GatewayConnect: `connect(u, process.env.PASSWORD)`, Limits: Limits{Timeout: time.Second, MaxRows: 10, MaxBytes: 1 << 20, MaxCellBytes: 1024, SchemaRows: 10, SQLBytes: 4096}}
	q, err := CheckMongo(MongoRequest{Op: MongoFind, Database: "shop", Collection: "orders"}, tgt.Limits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tgt.RunMongo(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ex.cmd, "--nodb") || !strings.Contains(ex.script, `(function(){try{var db=connect(`) || !strings.Contains(ex.script, "process.env.PASSWORD") {
		t.Fatalf("cmd = %s script = %s", ex.cmd, ex.script)
	}
}

func TestDocumentDBGuardRefusesWritesAndServerJS(t *testing.T) {
	t.Parallel()
	lim := Limits{Timeout: time.Second, MaxRows: 10, SQLBytes: 4096}
	for _, f := range []string{`{"$out":"x"}`, `{"$merge":{"into":"x"}}`, `{"$where":"1"}`, `{"a":{"$function":{}}}`, `{"$expr":{"$function":{}}}`, `{"$accumulator":{}}`, `{"a":{"$code":"x"}}`} {
		for _, req := range []MongoRequest{{Filter: json.RawMessage(f)}, {Projection: json.RawMessage(f)}} {
			req.Op, req.Database, req.Collection = MongoFind, "shop", "orders"
			if _, err := CheckMongo(req, lim); err == nil {
				t.Errorf("%s must be refused", f)
			}
		}
	}
	for _, op := range []MongoOp{"insertOne", "aggregate", "drop", "runCommand"} {
		if _, err := CheckMongo(MongoRequest{Op: op, Database: "shop", Collection: "orders"}, lim); err == nil {
			t.Errorf("%s must be refused", op)
		}
	}
}

// The reader stops at the truncation mark once the row cap is full, so the cursor must come first.
func TestMongoCursorIsPrintedBeforeTheTruncationMark(t *testing.T) {
	q, err := CheckMongo(MongoRequest{Op: MongoFind, Database: "shop", Collection: "orders"}, Limits{Timeout: time.Second, MaxRows: 2, SQLBytes: 64})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(q.script, mongoLastPrefix) > strings.Index(q.script, mongoMoreMark) {
		t.Fatalf("script = %s", q.script)
	}
}

type captureExec struct{ cmd, script string }

func (c *captureExec) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	raw, err := io.ReadAll(stdin)
	c.cmd, c.script = strings.Join(cmd, " "), string(raw)
	return io.NopCloser(strings.NewReader("LRDONE\n")), err
}
