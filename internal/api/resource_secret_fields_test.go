package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var sensitiveJSONName = regexp.MustCompile(`(?i)(secret|token|password)`)

// harmlessSensitiveName matches keys that mention a credential word but carry a flag, count, id or name,
// never the value itself.
var harmlessSensitiveName = regexp.MustCompile(`(?i)^(has_.*|.*_set|.*_count|.*_id|.*_ids|.*_keys|.*_keys_.*|.*_names|.*_held|.*_configured|.*_write_only|.*_usage.*|.*budget.*|.*_tokens|token_reveal|share_.*|copy_.*|allow_.*|environment_secret_env_keys|secret_keys_.*|secrets_.*)$`)

// responseStructName limits the scan to structs sent to clients, since request bodies legitimately carry credentials in.
var responseStructName = regexp.MustCompile(`(Resource|Response)$`)

// sensitiveFieldAllowlist names every API struct field whose JSON key looks like a credential but is
// deliberately serialized. Add an entry only with the reason it is safe (input-only request body, show-once
// value at creation, a name or flag rather than a value).
var sensitiveFieldAllowlist = map[string]string{ //nolint:gosec // field names and reasons, not credentials
	"sandboxPortResponse.TokenURL":                      "one-time provider link for a private port, returned only to the root caller that opened it, no-store, never stored, audited or listed",
	"previewGateRevealResource.Password":                "owner-only reveal of a generated preview gate password behind step-up, audited without the value, no-store",
	"bucketWebhookSecretResource.SigningSecret":         "returned once on create with no-store so the receiver can verify signatures; never listed again",
	"unusedReportResponse.Secrets":                      "names and ages of orphaned secret rows, never a value",
	"gitSourceResource.WebhookSecretGraceUntil":         "timestamp only, never the old secret",
	"agentTokenResponse.Token":                          "show-once agent token returned only when it is issued, never listed",
	"databaseNetworkResponse.PasswordRequired":          "a flag saying clients must authenticate, never a value",
	"pipelineResource.PRSecrets":                        "the pull request secrets policy word, never a secret value",
	"templateUpgradeBulkResponse.ConfirmToken":          "a digest of the previewed upgrade set, not a credential; it only proves the caller saw the dry run",
	"k8sAgentConnectResponse.JoinTokenExpiresAt":        "an expiry timestamp for the one-time join token, not a credential",
	"envContractRuleResource.Secret":                    "a flag saying the key must be a secret, never a value",
	"jobHeaderResource.SecretRef":                       "names an app env var, the value is never returned",
	"statusWebhookSecretResource.SigningSecret":         "show-once signing secret returned at create and rotate, never listed",
	"mcpTokenResponse.AccessToken":                      "OAuth token endpoint response per RFC 6749, issued once, no-store, short lived",
	"mcpTokenResponse.RefreshToken":                     "OAuth token endpoint response per RFC 6749, rotates on every use, only its hash is stored",
	"mcpTokenResponse.TokenType":                        "constant string Bearer, not a credential",
	"createMigrationAgentResponse.Token":                "show-once agent token returned at creation, never listed",
	"databaseRevealResponse.Password":                   "owner-only reveal behind step-up, audited, no-store",
	"k8sPullSecretListResponse.PullSecrets":             "names and registry hosts only, never credentials",
	"securityFindingsResponse.Secrets":                  "count of secret scan findings, never a value",
	"appResource.SecretEnv":                             "names of secret-backed vars, never values",
	"envDiffResource.SecretUnknown":                     "count of secret-backed keys not compared, no values",
	"appResource.Secrets":                               "write-only on create, toAppResource never sets it",
	"branchEnvOverrideResource.Secret":                  "bool flag",
	"appFileResource.Secret":                            "bool flag marking a secret-backed file, never its content",
	"environmentEnvEntryResource.Secret":                "bool flag",
	"sharedEnvVarResource.Secret":                       "bool flag",
	"prPreviewEnvResource.Secret":                       "bool flag",
	"environmentCloneResultResource.CopiedSecretValues": "bool flag",
	"gitDisconnectResource.TokenRevoked":                "bool flag, true only when the provider revocation call succeeded",
	"securitySessionsResponse.Tokens":                   "token metadata list (tokenResource carries no secret)",
	"myCredentialsResponse.Tokens":                      "token metadata list (tokenResource carries no secret)",
	"suggestionsResponse.Tokens":                        "token ids, names and ability lists only, no token value or hash",
	"userResource.MustChangePassword":                   "bool flag",
	"stackExchangeResponse.Token":                       "the minted stack credential, returned once to the authenticated OIDC exchanger",
	"ciExchangeResponse.Token":                          "the minted credential, returned to its requester by design",
	"cliPairResponse.Token":                             "minted credential returned once to the CLI that redeemed a single-use pairing code",
	"createNodeJoinTokenResponse.Token":                 "show-once join token at creation",
	"createTokenResponse.Token":                         "show-once API token at creation",
	"mailboxSecretResponse.Password":                    "show-once generated mailbox password on create and reset, never stored or listed",
	"trafficExportSinkResource.Token":                   "input-only request field, responses are built by trafficExportView and carry only token_set",
	"reenrollTokenResponse.Token":                       "show-once re-enroll token",
	"mintSessionLinkResponse.Token":                     "show-once sign-in link token for the requester",
	"mobilePairResponse.Token":                          "show-once mobile pairing token",
	"imageUpdateWebhookResource.Token":                  "show-once on rotate",
	"imageUpdateWebhookResource.SigningSecret":          "show-once on rotate",
	"pipelineWebhookResource.Token":                     "show-once on mint or rotate",
	"pipelineWebhookResource.Secret":                    "show-once on mint or rotate",
	"teamInviteResource.Token":                          "show-once on invite creation",
	"eventWebhookResource.SigningSecret":                "show-once on create and rotate",
	"gitSourceResource.WebhookSecret":                   "show-once on create and rotate, never on GET",
	"registrySettingsResource.Password":                 "show-once when a fresh credential is generated",
	"databaseCredentialResource.Password":               "explicit credential reveal endpoint for the database owner",
	"externalDatabasePasswordResponse.Password":         "explicit credential reveal endpoint",
	"buildHookResource.Token":                           "returned once on create and rotate, the only time the owner can copy the hook URL",
	"emailSettingsResource.SMTPPassword":                "shared with the PUT body, GET only fills the *_set flag",
	"emailSettingsResource.SESSecretAccessKey":          "shared with the PUT body, GET only fills the *_set flag",
	"emailSettingsResource.SESSMTPPassword":             "shared with the PUT body, GET only fills the *_set flag",
	"emailSettingsResource.PostmarkServerToken":         "shared with the PUT body, GET only fills the *_set flag",
	"emailProviderResource.SMTPPassword":                "shared with the write body, responses only fill the *_set flag",
	"emailProviderResource.SESSecretAccessKey":          "shared with the write body, responses only fill the *_set flag",
	"emailProviderResource.SESSMTPPassword":             "shared with the write body, responses only fill the *_set flag",
	"emailProviderResource.PostmarkServerToken":         "shared with the write body, responses only fill the *_set flag",
	"loginResponse.MFAToken":                            "short-lived pending-MFA handle, not a session credential",
	"loginApprovalPollResponse.MFAToken":                "short-lived pending-MFA handle, not a session credential",
	"twoFactorSetupResponse.Secret":                     "TOTP seed shown once to the enrolling user",
	"demoInfoResponse.Password":                         "public demo instance credentials, shown on purpose",
	"appLoginResponse.Password":                         "returned once when the login is set, with no-store",
	"externalGateResource.SigningSecret":                "returned once when created, with no-store",
	"wallboardLinkResource.Token":                       "returned once when the link is created, with no-store",
	"loginResponse.PasswordChangeRequired":              "boolean flag only, carries no password",
	"sessionInfoResponse.PasswordChangeRequired":        "boolean flag only, carries no password",
	"loginApprovalPollResponse.PasswordChangeRequired":  "boolean flag only, carries no password",
}

// TestAPIStructsDoNotSerializeSecretLookingFields fails when a JSON-tagged struct in this package gains a
// secret, token or password field that is not allowlisted with a reason, so a new response cannot leak one by accident.
func TestAPIStructsDoNotSerializeSecretLookingFields(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	seen := map[string]bool{}
	var offenders []string
	for _, f := range files {
		{
			ast.Inspect(f, func(n ast.Node) bool {
				ts, ok := n.(*ast.TypeSpec)
				if !ok {
					return true
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || !responseStructName.MatchString(ts.Name.Name) {
					return true
				}
				for _, fl := range st.Fields.List {
					key, ok := jsonKey(fl)
					if !ok || !sensitiveJSONName.MatchString(key) || harmlessSensitiveName.MatchString(key) || len(fl.Names) == 0 {
						continue
					}
					id := ts.Name.Name + "." + fl.Names[0].Name
					seen[id] = true
					if _, allowed := sensitiveFieldAllowlist[id]; !allowed {
						offenders = append(offenders, id+` (json:"`+key+`")`)
					}
				}
				return true
			})
		}
	}
	sort.Strings(offenders)
	for _, o := range offenders {
		t.Errorf("%s serializes a secret-looking field: remove it or allowlist it in sensitiveFieldAllowlist with a reason", o)
	}
	for id, reason := range sensitiveFieldAllowlist {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("allowlist entry %s has no reason", id)
		}
		if !seen[id] {
			t.Errorf("allowlist entry %s matches no struct field, remove it", id)
		}
	}
}

func jsonKey(f *ast.Field) (string, bool) {
	if f.Tag == nil {
		return "", false
	}
	tag := strings.Trim(f.Tag.Value, "`")
	_, rest, ok := strings.Cut(tag, `json:"`)
	if !ok {
		return "", false
	}
	val, _, _ := strings.Cut(rest, `"`)
	name, _, _ := strings.Cut(val, ",")
	if name == "" || name == "-" {
		return "", false
	}
	return name, true
}
