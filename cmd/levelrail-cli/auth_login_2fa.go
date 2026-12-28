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
func (c *authSessionClient) finishTwoFactor(ctx context.Context, prog, done, mfaToken string, stdin io.Reader, stderr io.Writer) (loginResponse, error) {
	// ref: 104df5f4494f
	typed, _ := ctx.Value(signInCodeKey{}).(string)
	if mfaToken == "" || (typed == "" && (ciMode || !approvalInteractive())) {
		return loginResponse{}, twoFactorRequiredError(prog, done)
	}
	req := verifyTwoFactorRequest{MFAToken: mfaToken, Code: typed}
	if typed == "" {
		var err error
		if req.Code, req.RecoveryCode, err = promptSecondFactor("Two-factor code (or recovery code): ", stdin, stderr); err != nil {
			return loginResponse{}, err
		}
	}
	var resp loginResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/auth/2fa/verify", req, &resp)
	c.codeSpent = err == nil
	return resp, err
}

type signInCodeKey struct{}

// withSignInCode lets --code answer the sign-in's second factor instead of a prompt.
func withSignInCode(ctx context.Context, code string) context.Context {
	return context.WithValue(ctx, signInCodeKey{}, strings.TrimSpace(code))
}

// proofCode picks the second factor that proves the action itself. The code that signed in cannot be
// used again, so it asks for the next one unless a recovery code was given.
func (c *authSessionClient) proofCode(code, recoveryCode string, stdin io.Reader, stderr io.Writer) (nextCode, nextRecovery string, err error) {
	if recoveryCode != "" {
		return "", recoveryCode, nil
	}
	if !c.codeSpent {
		return code, "", nil
	}
	if ciMode || !approvalInteractive() {
		return "", "", newValidationError("signing in used up the two-factor code and this action needs a second one: run it in a terminal, or use the dashboard")
	}
	return promptSecondFactor("That code is used up. Wait for the next two-factor code and enter it to confirm: ", stdin, stderr)
}

func promptSecondFactor(prompt string, stdin io.Reader, stderr io.Writer) (code, recoveryCode string, err error) {
	_, _ = fmt.Fprint(stderr, prompt)
	line, err := readLine(stdin)
	if err != nil && line == "" {
		return "", "", newValidationError("read two-factor code: %v", err)
	}
	switch typed := strings.TrimSpace(line); {
	case typed == "":
		return "", "", newValidationError("a two-factor code is required")
	case len(typed) == totpCodeLen && strings.Trim(typed, "0123456789") == "":
		return typed, "", nil
	default:
		return "", typed, nil
	}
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
