package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDeleteDesiredService_FormsGoWithTheCommit(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateForm(ctx, Form{ID: "f1", AppName: "web", Name: "contact", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO form_submissions (form_id, fields, created_at) VALUES ('f1', '{}', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	left := -1
	// The hook runs right after the commit, where a crash would stop the delete.
	db.SetServiceDeletedHook(func(string) {
		if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM forms) + (SELECT COUNT(*) FROM form_submissions)`).Scan(&left); err != nil {
			t.Error(err)
		}
	})
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("form rows at commit = %d, want 0", left)
	}
}

func TestCreateForm_RefusesAMissingApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	err := db.CreateForm(ctx, Form{ID: "f1", AppName: "gone", Name: "contact", CreatedAt: time.Now()})
	if !errors.Is(err, ErrServiceNotFound) {
		t.Fatalf("CreateForm() = %v, want ErrServiceNotFound", err)
	}
	if forms, _, err := db.ListForms(ctx, "gone"); err != nil || len(forms) != 0 {
		t.Fatalf("forms = %+v, %v, want none", forms, err)
	}
}
