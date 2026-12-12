// Package peerbackup lets one instance keep backups on another: the pairing code format and the per peer file space.
package peerbackup

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const codePrefix = "peer1_"

// Prefix is where the receiving instance serves peer file space.
const Prefix = "/api/v1/peer-backups/dav/"

// Code is what an admin copies from the receiving instance to the sending one.
type Code struct {
	URL    string `json:"u"`
	Secret string `json:"s"`
}

// ErrBadCode means the pasted text is not a pairing code.
var ErrBadCode = errors.New("not a pairing code")

// ErrBadURL means a peer address is not a plain https URL.
var ErrBadURL = errors.New("the address must be https, without credentials, query or fragment")

// CheckURL accepts only an https base address that cannot swallow the path appended to it.
func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, "?#") {
		return ErrBadURL
	}
	return nil
}

// Encode renders a code as one pasteable token.
func (c Code) Encode() string {
	// ref: 01bd21bdd9d5
	raw, _ := json.Marshal(c) //nolint:gosec // the code is meant to carry the secret to the other admin
	return codePrefix + base64.RawURLEncoding.EncodeToString(raw)
}

// Decode parses a pasted pairing code.
func Decode(s string) (Code, error) {
	body, ok := strings.CutPrefix(strings.TrimSpace(s), codePrefix)
	if !ok || len(body) > 4096 {
		return Code{}, ErrBadCode
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return Code{}, ErrBadCode
	}
	var c Code
	if err := json.Unmarshal(raw, &c); err != nil || c.Secret == "" || CheckURL(c.URL) != nil {
		return Code{}, ErrBadCode
	}
	c.URL = strings.TrimRight(c.URL, "/")
	return c, nil
}
