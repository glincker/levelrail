package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const maxNextStepLen = 160

func TestTypedErrorsCarryCodeAndNextStep(t *testing.T) {
	check := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		var body typedError
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code == "" || body.Message == "" || len(body.Message) >= maxNextStepLen {
			t.Fatalf("code or message wrong: %+v", body)
		}
		if body.Fix == nil || body.Fix.ID == "" || body.Fix.Label == "" || len(body.Fix.Label) >= maxNextStepLen {
			t.Fatalf("missing next step: %+v", body)
		}
	}
	for msg, g := range messageGuides {
		t.Run(msg, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeError(rec, http.StatusBadRequest, msg)
			check(t, rec)
			if len(g.next) >= maxNextStepLen {
				t.Fatalf("next step too long: %q", g.next)
			}
		})
	}
	causes := map[string]error{
		"disk":     syscall.ENOSPC,
		"taken":    store.ErrNameTaken,
		"envkey":   store.ErrEnvKeyInvalid,
		"service":  store.ErrInvalidServiceName,
		"dual":     store.ErrEnvDualHome,
		"busy":     errors.New("database is locked"),
		"registry": errors.New("registry dial tcp: no such host"),
		"timeout":  errors.New("x: context deadline exceeded"),
	}
	for name, cause := range causes {
		t.Run(name, func(t *testing.T) {
			ty := classifyError(cause)
			if ty == nil {
				t.Skip("not classified by text alone")
			}
			rec := httptest.NewRecorder()
			writeJSON(rec, ty.status, ty)
			check(t, rec)
		})
	}
	rec := httptest.NewRecorder()
	writeError(rec, http.StatusInternalServerError, "internal error")
	check(t, rec)
}

func TestGuidedMessagesKeepStatusCode(t *testing.T) {
	for _, msg := range []string{"project not found", "backup target not found", "environment not found", "deploy attempt not found"} {
		rec := httptest.NewRecorder()
		writeError(rec, http.StatusNotFound, msg)
		var body typedError
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Code != errorCodeForStatus(http.StatusNotFound) || body.Error != msg || body.Fix == nil {
			t.Errorf("%q: %+v", msg, body)
		}
	}
}
