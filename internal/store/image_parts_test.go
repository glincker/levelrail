package store

import (
	"context"
	"testing"
)

func TestImagePartsReplaceAndForget(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, found, err := db.GetImageParts(ctx, "acme/web:1"); found || err != nil {
		t.Fatalf("unknown tag: found=%v err=%v", found, err)
	}
	p := ImageParts{Tag: "acme/web:1", AppName: "web", Ref: "reg.example/acme/web:1", Digest: "sha256:a", MainPlatform: "linux/amd64",
		Parts: map[string]string{"linux/amd64": "sha256:b", "linux/arm64": "sha256:c"}}
	if err := db.SaveImageParts(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Parts["linux/arm64"] = "sha256:d"
	if err := db.SaveImageParts(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, found, err := db.GetImageParts(ctx, p.Tag)
	if err != nil || !found || got.Parts["linux/arm64"] != "sha256:d" || got.MainPlatform != "linux/amd64" || got.Ref != p.Ref {
		t.Fatalf("got %+v found=%v err=%v", got, found, err)
	}
	if err := db.DeleteImageParts(ctx, p.Tag); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := db.GetImageParts(ctx, p.Tag); found {
		t.Fatal("parts survived the delete")
	}
}
