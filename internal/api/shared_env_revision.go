package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/store"
)

const envChangedMessage = "variables changed since you read them, read again and retry"

// sharedEnvWriteMu keeps the If-Match comparison and the write it guards in one step, so every
// writer of shared rows takes it. Lock order: app names, run keys, then this.
var sharedEnvWriteMu sync.Mutex

// sharedEnvRevisionKey is random per process, so a revision cannot be used to guess values offline.
// A restart changes every revision, which costs one refused save.
var sharedEnvRevisionKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return key
})

// sharedEnvRevision covers each row's write time, so writing a guessed value back never repeats the
// old revision, and the secret keys, so marking one makes an open plain editor stale.
func sharedEnvRevision(label, id string, rows []store.SharedEnvVar) string {
	raw, _ := json.Marshal([]any{label, id, rows})
	mac := hmac.New(sha256.New, sharedEnvRevisionKey())
	_, _ = mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func setSharedEnvETag(w http.ResponseWriter, label, id string, rows []store.SharedEnvVar) {
	w.Header().Set("ETag", `"`+sharedEnvRevision(label, id, rows)+`"`)
}

// plainSharedVars returns the values of the rows that are not secret.
func plainSharedVars(rows []store.SharedEnvVar) map[string]string {
	vars := make(map[string]string, len(rows))
	for _, row := range rows {
		if !row.Secret {
			vars[row.Key] = row.Value
		}
	}
	return vars
}

// sharedEnvStale reports an If-Match that no longer names current; no header means no check.
func sharedEnvStale(r *http.Request, label, id string, current []store.SharedEnvVar) bool {
	match := strings.Trim(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("If-Match")), "W/"), `"`)
	return match != "" && match != sharedEnvRevision(label, id, current)
}
