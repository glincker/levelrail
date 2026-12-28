package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestHandleListUsers_OwnedTokenSeesItsOwner(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, id := range []string{"owner", "other"} {
		if err := db.CreateUser(ctx, store.User{ID: id, Email: id + "@x.test", DisplayName: id, Abilities: []string{AbilityRead}, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	const plain = "owned-read-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_owned", Name: "cli", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, CreatedAt: time.Now(), OwnerUserID: "owner"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, "/api/v1/users", "", plain))
	var got []userResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(got) != 1 || got[0].ID != "owner" {
		t.Fatalf("got %+v, want only the token owner", got)
	}
}
