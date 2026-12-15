package cloudflarehub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// r2WriteGroup is the permission group an S3 key needs to read, write and delete objects in a bucket.
const r2WriteGroup = "Workers R2 Storage Bucket Item Write"

// R2Credentials are S3 keys derived from an account token scoped to one bucket.
type R2Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	TokenID         string
}

type cfPermissionGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (r *R2Client) tokensPath(tail string) string {
	// ref: e84eb0e20651
	return "/accounts/" + url.PathEscape(r.AccountID) + "/tokens" + tail
}

// MintBucketCredentials creates an account token limited to one bucket and returns the S3 key pair
// R2 derives from it: the key id is the token id and the secret is the SHA-256 hex of the token value.
func (r *R2Client) MintBucketCredentials(ctx context.Context, bucket, tokenName string) (R2Credentials, error) {
	if err := r.check(); err != nil {
		return R2Credentials{}, err
	}
	var groups []cfPermissionGroup
	if err := r.C.Do(ctx, http.MethodGet, r.tokensPath("/permission_groups"), nil, nil, &groups); err != nil {
		return R2Credentials{}, err
	}
	groupID := ""
	for _, g := range groups {
		if strings.EqualFold(g.Name, r2WriteGroup) {
			groupID = g.ID
			break
		}
	}
	if groupID == "" {
		return R2Credentials{}, &ForbiddenError{Permission: r2WriteGroup}
	}
	resource := "com.cloudflare.edge.r2.bucket." + r.AccountID + "_default_" + bucket
	body := map[string]any{
		"name": tokenName,
		"policies": []map[string]any{{
			"effect":            "allow",
			"resources":         map[string]string{resource: "*"},
			"permission_groups": []map[string]string{{"id": groupID}},
		}},
	}
	var res struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}
	if err := r.C.Do(ctx, http.MethodPost, r.tokensPath(""), nil, body, &res); err != nil {
		return R2Credentials{}, err
	}
	if res.ID == "" || res.Value == "" {
		return R2Credentials{}, errors.New("cloudflare returned no token value")
	}
	sum := sha256.Sum256([]byte(res.Value))
	return R2Credentials{AccessKeyID: res.ID, SecretAccessKey: hex.EncodeToString(sum[:]), TokenID: res.ID}, nil
}

// RevokeToken deletes a minted account token, used to clean up when the target cannot be saved.
func (r *R2Client) RevokeToken(ctx context.Context, tokenID string) error {
	if err := r.check(); err != nil {
		return err
	}
	return r.C.Do(ctx, http.MethodDelete, r.tokensPath("/"+url.PathEscape(tokenID)), nil, nil, nil)
}
