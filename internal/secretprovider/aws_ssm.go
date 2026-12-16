package secretprovider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const ssmSigningName = "ssm"

var ssmNamePattern = regexp.MustCompile(`^(arn:[A-Za-z0-9:/_.\-]+|/?[A-Za-z0-9_.\-]+(/[A-Za-z0-9_.\-]+)*(:[A-Za-z0-9_.\-]+)?)$`)

// parseSSM reads <provider>/<parameter>[:version-or-label]. A name holding slashes
// is hierarchical and gets the leading slash Parameter Store requires.
func parseSSM(rest string) (Ref, bool, error) {
	// ref: 707b0fa0f937
	bad := func(msg string) (Ref, bool, error) { return Ref{}, true, errors.New(msg) }
	provider, id, found := strings.Cut(rest, "/")
	if !found || provider == "" || id == "" {
		return bad("reference must look like awsps://<provider>/<parameter-name>")
	}
	name, err := url.PathUnescape(id)
	if err != nil || len(name) > 2048 {
		return bad("awsps parameter name is not valid")
	}
	name = ssmName(name)
	if !ssmNamePattern.MatchString(name) {
		return bad("awsps parameter name is not valid")
	}
	return Ref{Type: TypeAWSSSM, Provider: provider, Name: name}, true, nil
}

func ssmName(name string) string {
	if strings.Contains(name, "/") && !strings.HasPrefix(name, "arn:") && !strings.HasPrefix(name, "/") {
		return "/" + name
	}
	return name
}

func (r *Resolver) fetchSSM(ctx context.Context, cfg Config, token string, ref Ref, t Tunables) (string, error) {
	var out struct {
		Parameter struct {
			Value *string `json:"Value"`
		} `json:"Parameter"`
	}
	if !ssmNamePattern.MatchString(ref.Name) {
		return "", fmt.Errorf("%s: parameter name is not valid", cfg.Type)
	}
	payload := map[string]any{"Name": ref.Name, "WithDecryption": true}
	if err := r.callAWS(ctx, cfg, token, "AmazonSSM.GetParameter", payload, t, &out); err != nil {
		return "", err
	}
	if out.Parameter.Value == nil {
		return "", fmt.Errorf("%s: %w", cfg.Type, ErrNotFound)
	}
	return *out.Parameter.Value, nil
}

// testSSM lists one parameter's metadata; it needs ssm:DescribeParameters and reads no value.
func (r *Resolver) testSSM(ctx context.Context, cfg Config, token string, t Tunables) error {
	return r.callAWS(ctx, cfg, token, "AmazonSSM.DescribeParameters", map[string]int{"MaxResults": 1}, t, nil)
}
