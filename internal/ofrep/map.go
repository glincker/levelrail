// Package ofrep holds the wire shapes of the OpenFeature Remote Evaluation Protocol for boolean flags.
package ofrep

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// MaxBodyBytes bounds an evaluation request.
const MaxBodyBytes = 64 << 10

// Error codes and reasons from the protocol.
const (
	CodeParseError     = "PARSE_ERROR"
	CodeInvalidContext = "INVALID_CONTEXT"
	CodeFlagNotFound   = "FLAG_NOT_FOUND"

	ReasonStatic         = "STATIC"
	ReasonTargetingMatch = "TARGETING_MATCH"
	ReasonSplit          = "SPLIT"
	ReasonDisabled       = "DISABLED"
)

// Context is an evaluation context as the flag evaluator takes it.
type Context struct {
	TargetingKey string
	Environment  string
	Attributes   map[string]string
}

// Success is the answer for a flag that was evaluated.
type Success struct {
	Key     string `json:"key"`
	Reason  string `json:"reason"`
	Variant string `json:"variant"`
	Value   bool   `json:"value"`
}

// Failure is the answer for a request that could not be evaluated.
type Failure struct {
	Key          string `json:"key"`
	ErrorCode    string `json:"errorCode"`
	ErrorDetails string `json:"errorDetails,omitempty"`
}

// ParseContext reads a request body. The returned code is empty on success. Objects, lists and
// nulls are skipped: flag rules only match plain values.
func ParseContext(body []byte) (Context, string, error) {
	// ref: ba464986f988
	var req struct {
		Context map[string]any `json:"context"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&req); err != nil {
		return Context{}, CodeParseError, errors.New("the body is not a JSON object with a context")
	}
	if req.Context == nil {
		return Context{}, CodeInvalidContext, errors.New("context is required")
	}
	out := Context{Attributes: map[string]string{}}
	for name, raw := range req.Context {
		var value string
		switch v := raw.(type) {
		case string:
			value = v
		case bool:
			value = strconv.FormatBool(v)
		case json.Number:
			value = v.String()
		default:
			if name == "targetingKey" {
				return Context{}, CodeInvalidContext, errors.New("targetingKey must be a string")
			}
			continue
		}
		switch name {
		case "targetingKey":
			out.TargetingKey = value
		case "environment":
			out.Environment = value
		default:
			out.Attributes[name] = value
		}
	}
	return out, "", nil
}

// Bulk answers a bulk evaluation.
type Bulk struct {
	Flags []Success `json:"flags"`
}

// BulkFailure is the answer when a whole bulk request could not be evaluated.
type BulkFailure struct {
	ErrorCode    string `json:"errorCode"`
	ErrorDetails string `json:"errorDetails,omitempty"`
}

// ETag is a strong validator over an encoded answer.
func ETag(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// Matches reports whether an If-None-Match header names etag.
func Matches(header, etag string) bool {
	for _, v := range strings.Split(header, ",") {
		if v = strings.TrimPrefix(strings.TrimSpace(v), "W/"); v == etag || v == "*" {
			return true
		}
	}
	return false
}

// Result builds the answer for an evaluated flag.
func Result(key, reason string, on bool) Success {
	variant := "off"
	if on {
		variant = "on"
	}
	return Success{Key: key, Reason: reason, Variant: variant, Value: on}
}
