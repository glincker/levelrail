// Package workloadid mints and delivers OIDC tokens to running apps so they can
// prove who they are to a cloud provider or Vault without a stored secret.
package workloadid

import (
	"fmt"
	"regexp"
	"strings"
)

// DefaultProject names the project segment of the subject for an app filed under none.
const DefaultProject = "default"

// Subject is the OIDC "sub" claim a trust policy matches: app:<project>/<app>.
func Subject(project, app string) string {
	// ref: 3b2cd9bc67ad
	// ref: 4a7e1c90d3b8
	if project == "" {
		project = DefaultProject
	}
	return "app:" + project + "/" + app
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// FileName turns an audience into the token file name inside the app's identity directory.
func FileName(audience string) string {
	n := strings.Trim(unsafeName.ReplaceAllString(audience, "_"), "._")
	if n == "" {
		n = "token"
	}
	return n + ".jwt"
}

// Snippet is a copy and paste trust setup for one provider.
type Snippet struct {
	Provider string `json:"provider"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// Snippets builds trust setups from the real issuer, subject and first audience.
func Snippets(issuer, subject, audience string) []Snippet {
	if audience == "" {
		audience = "<audience>"
	}
	host := strings.TrimPrefix(strings.TrimPrefix(issuer, "https://"), "http://")
	return []Snippet{
		{Provider: "aws", Title: "AWS IAM role trust policy", Body: fmt.Sprintf(`{
  "Effect": "Allow",
  "Principal": {"Federated": "arn:aws:iam::<account-id>:oidc-provider/%[1]s"},
  "Action": "sts:AssumeRoleWithWebIdentity",
  "Condition": {
    "StringEquals": {
      "%[1]s:aud": "%[2]s",
      "%[1]s:sub": "%[3]s"
    }
  }
}`, host, audience, subject)},
		{Provider: "gcp", Title: "GCP workload identity pool provider", Body: fmt.Sprintf(`gcloud iam workload-identity-pools providers create-oidc <provider> \
  --location=global --workload-identity-pool=<pool> \
  --issuer-uri=%s \
  --allowed-audiences=%s \
  --attribute-mapping=google.subject=assertion.sub \
  --attribute-condition="assertion.sub == '%s'"`, issuer, audience, subject)},
		{Provider: "azure", Title: "Azure federated credential", Body: fmt.Sprintf(`az ad app federated-credential create --id <app-object-id> --parameters '{
  "name": "levelrail-app",
  "issuer": "%s",
  "subject": "%s",
  "audiences": ["%s"]
}'`, issuer, subject, audience)},
		{Provider: "vault", Title: "Vault JWT auth role", Body: fmt.Sprintf(`vault write auth/jwt/config oidc_discovery_url=%[1]s bound_issuer=%[1]s
vault write auth/jwt/role/levelrail-app role_type=jwt user_claim=sub \
  bound_audiences=%[2]s bound_subject=%[3]s policies=<policy> ttl=15m`, issuer, audience, subject)},
	}
}
