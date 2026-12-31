package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestAddChartNoteCapHoldsUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	const limit = 3
	var wg sync.WaitGroup
	errs := make(chan error, 3*limit)
	for range 3 * limit {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := db.AddChartNote(ctx, ChartNote{AppName: "web", At: time.Now(), Text: "n"}, limit)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, ErrChartNoteLimit) {
			t.Fatal(err)
		}
	}
	notes, err := db.ListChartNotes(ctx, "web", 100)
	if err != nil || len(notes) != limit {
		t.Fatalf("notes = %d %v, want %d", len(notes), err, limit)
	}
}
