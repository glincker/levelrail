package runtimesettings

import "strings"

// KeySecretReveal is under auth. so agents can read it but never write it.
const KeySecretReveal = "auth.secret_reveal" //nolint:gosec // setting key, not a credential

// Secret reveal modes, from weakest to strongest.
const (
	SecretRevealAllow    = "allow"
	SecretRevealStepUp   = "step_up"
	SecretRevealDisabled = "disabled"
)

func secretRevealFromEnv(raw string) (string, error) {
	// ref: dfd6c606d33d
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "", "step-up", "stepup":
		return SecretRevealStepUp, nil
	default:
		return v, nil
	}
}

func init() {
	Register(Definition{
		Key: KeySecretReveal, Category: CategorySecurity, Kind: KindString, Default: SecretRevealStepUp,
		Env: "APP_SECRET_REVEAL", Apply: ApplyLive, Risk: RiskWeakensSecurity, FailClosed: true, Sensitive: true, AuditPlain: true, GuardReset: true,
		AllowedStrings: []string{SecretRevealDisabled, SecretRevealStepUp, SecretRevealAllow},
		StrengthOrder:  []string{SecretRevealAllow, SecretRevealStepUp, SecretRevealDisabled},
		EnvConvert:     secretRevealFromEnv,
		Title:          "Secret reveal",
		Description:    "How a stored secret value can be read back. step_up asks for a password, code or passkey first, disabled makes values write-only, and allow shows them to anyone holding read:sensitive without a confirmation. An invalid value counts as disabled. The current mode is shown on each app's environment page.",
	})
}
