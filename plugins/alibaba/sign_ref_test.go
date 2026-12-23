package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// Reference V3 signer, test only: it plays the gateway that checks what the SDK signed.
const (
	algorithm = "ACS3-HMAC-SHA256"
	emptySHA  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, pctEncode(k)+"="+pctEncode(v))
		}
	}
	return strings.Join(parts, "&")
}

func hmacHex(secret, msg string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}

func signCanonical(id, secret, canonical, names string) string {
	h := sha256.Sum256([]byte(canonical))
	return algorithm + " Credential=" + id + ",SignedHeaders=" + names + ",Signature=" + hmacHex(secret, algorithm+"\n"+hex.EncodeToString(h[:]))
}

// signV3 is the documented worked example: an ECS POST with an empty body and parameters in the query.
func signV3(c creds, host, action, query, date, nonce string) string {
	names := "host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version"
	canonical := strings.Join([]string{"POST", "/", query,
		"host:" + host + "\nx-acs-action:" + action + "\nx-acs-content-sha256:" + emptySHA + "\nx-acs-date:" + date +
			"\nx-acs-signature-nonce:" + nonce + "\nx-acs-version:" + apiVersion + "\n", names, emptySHA}, "\n")
	return signCanonical(c.AccessKeyID, c.AccessKeySecret, canonical, names)
}

// expectedAuth recomputes the Authorization value from the headers the request really carried.
func expectedAuth(r *http.Request, id, secret string) string {
	auth := r.Header.Get("Authorization")
	names := ""
	for _, p := range strings.Split(auth, ",") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(p), "SignedHeaders="); ok {
			names = v
		}
	}
	var b strings.Builder
	for _, n := range strings.Split(names, ";") {
		v := r.Header.Get(n)
		if n == "host" {
			v = r.Host
		}
		b.WriteString(n + ":" + strings.TrimSpace(v) + "\n")
	}
	canonical := strings.Join([]string{r.Method, "/", canonicalQuery(r.URL.Query()), b.String(), names, r.Header.Get("x-acs-content-sha256")}, "\n")
	return signCanonical(id, secret, canonical, names)
}
