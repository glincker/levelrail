package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const (
	testReadTimeout = 300 * time.Millisecond
	testBodyStall   = 3 * testReadTimeout
)

type stalledReader struct {
	r       io.Reader
	stalled bool
}

func (s *stalledReader) Read(p []byte) (int, error) {
	if !s.stalled {
		s.stalled = true
		time.Sleep(testBodyStall)
	}
	return s.r.Read(p)
}

// slowPost sends half the body, stalls past the server's ReadTimeout, then sends the rest.
// Status 0 means the server dropped the connection.
func slowPost(t *testing.T, rt *Router, path string, body []byte, auth func(*http.Request)) int {
	t.Helper()
	srv := httptest.NewUnstartedServer(rt.Handler())
	srv.Config.ReadTimeout = testReadTimeout
	srv.Start()
	defer srv.Close()
	half := len(body) / 2
	slow := io.MultiReader(bytes.NewReader(body[:half]), &stalledReader{r: bytes.NewReader(body[half:])})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, slow)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = int64(len(body))
	auth(req)
	res, err := srv.Client().Do(req)
	if err != nil {
		return 0
	}
	defer func() { _ = res.Body.Close() }()
	return res.StatusCode
}

func TestSlowUploadsOutlastReadTimeout(t *testing.T) {
	t.Run("source upload", func(t *testing.T) {
		rt, _, _, cookie := newUploadRouter(t)
		arc := uploadArchive(t, map[string]string{"Dockerfile": "FROM scratch"})
		got := slowPost(t, rt, "/api/v1/apps/web/uploads", arc, func(r *http.Request) { r.AddCookie(cookie) })
		if got != http.StatusCreated {
			t.Fatalf("status = %d, want 201", got)
		}
	})
	t.Run("database import", func(t *testing.T) {
		rt, _, fake, tok := newImportFixture(t, "")
		got := slowPost(t, rt, "/api/v1/databases/main/import", []byte("select 1;"), func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+tok)
		})
		if got != http.StatusOK || fake.restores != 1 {
			t.Fatalf("status = %d restores = %d, want 200 and 1", got, fake.restores)
		}
	})
}

func TestSlowJSONBodyIsStillCut(t *testing.T) {
	rt, db := newTestRouter(t)
	tok := seedMatrixToken(t, db, "root-slow", []string{AbilityRoot})
	got := slowPost(t, rt, "/api/v1/apps", []byte(`{"name":"slow","image":"nginx:1.27","port":80}`), func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+tok)
	})
	if got >= 200 && got < 300 {
		t.Fatalf("status = %d, want the slow JSON body cut", got)
	}
}
