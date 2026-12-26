package fixit

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestDualCopyFix(t *testing.T) {
	list := []DualCopy{{App: "web", Key: "K"}, {App: "web", Key: "L", Blocked: "the app is protected"}, {App: "hidden", Key: "M"}}
	var removed []string
	see := func(app string) bool { return app == "web" }
	f := DualCopyFix(DualCopyDeps{
		List:    func(context.Context) ([]DualCopy, error) { return list, nil },
		Visible: func(context.Context) func(string) bool { return see },
		Remove: func(_ context.Context, c DualCopy, _ string) error {
			removed = append(removed, c.App+"/"+c.Key)
			return nil
		},
	})
	a, err := f.Detect(context.Background())
	if err != nil || !a.Failing || len(a.Changes) != 2 {
		t.Fatalf("Detect = %+v, %v", a, err)
	}
	for _, c := range a.Changes {
		if strings.Contains(c.Label+c.Detail+a.Detail, "hidden") {
			t.Fatalf("an app the caller cannot read was named: %+v", c)
		}
	}
	params := map[string]string{a.Param.Name: a.Param.Default}
	if err := f.Run(context.Background(), Input{Actor: "sam"}); !errors.Is(err, ErrNotReady) || removed != nil {
		t.Fatalf("unreviewed Run = %v, removed %v", err, removed)
	}
	list = append(list, DualCopy{App: "web", Key: "N"})
	if err := f.Run(context.Background(), Input{Actor: "sam", Params: params}); !errors.Is(err, ErrNotReady) || removed != nil {
		t.Fatalf("Run after the list grew = %v, removed %v", err, removed)
	}
	list = list[:3]
	if err := f.Run(context.Background(), Input{Actor: "sam", Params: params}); err != nil || !slices.Equal(removed, []string{"web/K"}) {
		t.Fatalf("Run = %v, removed %v", err, removed)
	}
	if !f.NoStanding {
		t.Fatal("the fix must not run unattended")
	}
}

func TestDualCopyFixErrorNamesNoApp(t *testing.T) {
	f := DualCopyFix(DualCopyDeps{
		List:    func(context.Context) ([]DualCopy, error) { return []DualCopy{{App: "shop", Key: "K"}}, nil },
		Visible: func(context.Context) func(string) bool { return func(string) bool { return true } },
		Remove: func(context.Context, DualCopy, string) error {
			return errors.New(`check app protection "shop": boom`)
		},
	})
	a, err := f.Detect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	err = f.Run(context.Background(), Input{Params: map[string]string{a.Param.Name: a.Param.Default}})
	if err == nil || strings.Contains(err.Error(), "shop") {
		t.Fatalf("Run = %v, want an error naming no app", err)
	}
}
