package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// decodeJSON reads a size-capped JSON body into T and writes the standard 400
// itself, so handlers only branch on ok.
func decodeJSON[T any](w http.ResponseWriter, r *http.Request, limit int64, opts ...decodeOpt) (T, bool) {
	var cfg decodeCfg
	for _, o := range opts {
		o(&cfg)
	}
	var v T
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if cfg.strict {
		dec.DisallowUnknownFields()
	}
	err := dec.Decode(&v)
	switch {
	case cfg.allowEmpty && errors.Is(err, io.EOF):
		err = nil
	case err == nil && cfg.single:
		if _, terr := dec.Token(); !errors.Is(terr, io.EOF) {
			err = errors.New("trailing data")
		}
	}
	if err != nil {
		msg := cfg.message
		if msg == "" {
			msg = "invalid request body"
		}
		status := http.StatusBadRequest
		var over *http.MaxBytesError
		if cfg.tooLarge && errors.As(err, &over) {
			status, msg = http.StatusRequestEntityTooLarge, "request body is too large"
		}
		writeError(w, status, msg)
		var zero T
		return zero, false
	}
	return v, true
}

type decodeCfg struct {
	strict     bool
	allowEmpty bool
	single     bool
	message    string
	tooLarge   bool
}

type decodeOpt func(*decodeCfg)

// decodeStrict rejects unknown fields.
func decodeStrict() decodeOpt { return func(c *decodeCfg) { c.strict = true } }

// decodeAllowEmpty treats an absent body as the zero value, for all-optional requests.
func decodeAllowEmpty() decodeOpt { return func(c *decodeCfg) { c.allowEmpty = true } }

// decodeSingle rejects data after the first JSON value.
func decodeSingle() decodeOpt { return func(c *decodeCfg) { c.single = true } }

// decodeTooLarge answers 413 instead of 400 when the body is over the limit.
func decodeTooLarge() decodeOpt { return func(c *decodeCfg) { c.tooLarge = true } }

// decodeMessage overrides the 400 message for sites with their own wording.
func decodeMessage(m string) decodeOpt { return func(c *decodeCfg) { c.message = m } }

// decodeJSONPart strictly decodes one JSON part of a multipart body, reading at most limit bytes.
func decodeJSONPart(part io.Reader, limit int64, dst any) error {
	dec := json.NewDecoder(io.LimitReader(part, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
