package backup

import (
	"context"
	"strings"
	"testing"
)

func TestRoutedHead_LocalDestination(t *testing.T) {
	ctx := context.Background()
	r := Routed{LocalRoot: t.TempDir()}
	dest := Destination{Endpoint: LocalEndpointScheme, Bucket: "proof"}
	if err := r.Upload(ctx, dest, "db/one.sql.gz", strings.NewReader("abc"), 3); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}

	got, err := r.Head(ctx, dest, "db/one.sql.gz")
	if err != nil || !got.Exists || got.Size != 3 {
		t.Fatalf("Head() = %+v, %v", got, err)
	}
	got, err = r.Head(ctx, dest, "db/one.sql")
	if err != nil || got.Exists {
		t.Fatalf("Head() of a missing key = %+v, %v", got, err)
	}
}
