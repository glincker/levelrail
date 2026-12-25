package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// totpCodeLen tells an authenticator code from a recovery code.
const totpCodeLen = 6

type verifyTwoFactorRequest struct {
	MFAToken     string `json:"mfa_token"`
	Code         string `json:"code,omitempty"`
	RecoveryCode string `json:"recovery_code,omitempty"`
}

// finishTwoFactor proves the second factor through the server's own verify step, only when a person can type it.
func (c *authSessionClient) finishTwoFactor(ctx context.Context, prog, done, mfaToken string, stdin io.Reader, stderr io.Writer) error {
	// ref: 104df5f4494f
	if ciMode || mfaToken == "" || !approvalInteractive() {
		return twoFactorRequiredError(prog, done)
	}
	_, _ = fmt.Fprint(stderr, "Two-factor code (or recovery code): ")
	line, err := readLine(stdin)
	if err != nil && line == "" {
		return newValidationError("read two-factor code: %v", err)
	}
	req := verifyTwoFactorRequest{MFAToken: mfaToken}
	switch code := strings.TrimSpace(line); {
	case code == "":
		return newValidationError("a two-factor code is required")
	case len(code) == totpCodeLen && strings.Trim(code, "0123456789") == "":
		req.Code = code
	default:
		req.RecoveryCode = code
	}
	return c.do(ctx, http.MethodPost, "/api/v1/auth/2fa/verify", req, nil)
}

// readLine reads byte by byte so input meant for a later prompt is not buffered away.
func readLine(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				return b.String(), nil
			}
			b.WriteByte(buf[0])
		}
		if err != nil {
			return b.String(), err
		}
	}
}
