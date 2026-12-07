// Package auditchain holds the pure audit hash chain functions shared by the
// store and the offline export verifier. It has no database or secret access.
package auditchain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
)

// Chain algorithm markers stored per row: keyed (HMAC) or plain SHA-256.
const (
	AlgKeyed = "k"
	AlgPlain = "h"
)

// Fields are the row values the chain hash covers, in hash order.
type Fields struct {
	ID, ActorType, ActorID, ActorName, Ability, Method, Path string
	Status                                                   int
	RemoteAddr, CreatedAt, ClientKind                        string
	AgentName, AgentClient, Action, OnBehalfOf, Detail       string
}

// Payload is the byte string hashed for a row chained after prev.
func Payload(prev string, f Fields) []byte {
	// ref: 52e7afd359c5
	fields, _ := json.Marshal([]string{
		f.ID, f.ActorType, f.ActorID, f.ActorName, f.Ability, f.Method, f.Path, strconv.Itoa(f.Status),
		f.RemoteAddr, f.CreatedAt, f.ClientKind, f.AgentName, f.AgentClient, f.Action, f.OnBehalfOf, f.Detail,
	})
	return append([]byte(prev+"\n"), fields...)
}

// Digest hashes payload: HMAC-SHA256 under key for AlgKeyed, else SHA-256.
func Digest(key []byte, alg string, payload []byte) string {
	if alg == AlgKeyed {
		mac := hmac.New(sha256.New, key)
		mac.Write(payload)
		return hex.EncodeToString(mac.Sum(nil))
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
