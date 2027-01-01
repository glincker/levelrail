package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type parkedReadStore struct {
	parkedDomainStore
	row store.ParkedDomain
	err error
}

func (s parkedReadStore) GetParkedDomain(context.Context, string) (store.ParkedDomain, error) {
	return s.row, s.err
}

func TestAuthorizeParkedOriginReadResult(t *testing.T) {
	rt, _ := newTestRouter(t)
	for name, tc := range map[string]struct {
		err  error
		want bool
		code int
	}{
		"not found":  {store.ErrParkedDomainNotFound, false, http.StatusNotFound},
		"no origin":  {nil, true, http.StatusOK},
		"read error": {errors.New("disk I/O error"), false, http.StatusInternalServerError},
		"store busy": {errors.New("database is locked"), false, http.StatusServiceUnavailable},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		_, got := rt.authorizeParkedOrigin(rec, req, parkedReadStore{err: tc.err}, "a.example.com")
		if got != tc.want || rec.Code != tc.code {
			t.Errorf("%s: got %v %d, want %v %d", name, got, rec.Code, tc.want, tc.code)
		}
	}
}
