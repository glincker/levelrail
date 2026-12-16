package ingress

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// LibraryCertReport is what validation found. It never carries key material.
type LibraryCertReport struct {
	KeyMatches        bool      `json:"key_matches"`
	ChainReordered    bool      `json:"chain_reordered"`
	ChainLength       int       `json:"chain_length"`
	Trusted           bool      `json:"trusted"`
	TrustProblem      string    `json:"trust_problem,omitempty"`
	Subject           string    `json:"subject,omitempty"`
	Issuer            string    `json:"issuer,omitempty"`
	NotBefore         time.Time `json:"not_before"`
	NotAfter          time.Time `json:"not_after"`
	DaysLeft          int       `json:"days_left"`
	Expired           bool      `json:"expired"`
	ExpiresSoon       bool      `json:"expires_soon"`
	SANs              []string  `json:"sans"`
	Fingerprint       string    `json:"fingerprint,omitempty"`
	KeyAlgorithm      string    `json:"key_algorithm,omitempty"`
	KeyBits           int       `json:"key_bits,omitempty"`
	WeakKey           bool      `json:"weak_key"`
	SHA1Signature     bool      `json:"sha1_signature"`
	MissingServerAuth bool      `json:"missing_server_auth"`
	Errors            []string  `json:"errors"`
	Warnings          []string  `json:"warnings"`
}

// ValidatedLibraryCert is a checked pair; ChainPEM is the repaired leaf-first chain.
type ValidatedLibraryCert struct {
	Report   LibraryCertReport
	ChainPEM string
	// KeyPEM is the normalized key, the one to store.
	KeyPEM string
	Leaf   *x509.Certificate
}

// OK reports whether the pair may be stored and served.
func (v ValidatedLibraryCert) OK() bool { return v.Leaf != nil && len(v.Report.Errors) == 0 }

// minRSABits and minECDSABits are the smallest keys public CAs and browsers still accept.
const (
	minRSABits   = 2048
	minECDSABits = 256
)

// ValidateLibraryCert checks a certificate chain and private key for the own
// certificates library; a chain longer than maxChain is refused. extraRoots, when
// set, are trusted besides the system roots. Messages are fixed strings so no
// parser output can echo key bytes.
func ValidateLibraryCert(certPEM, keyPEM string, now time.Time, warnDays, maxChain int, extraRoots *x509.CertPool) ValidatedLibraryCert {
	// ref: 7bc567cc3264
	var out ValidatedLibraryCert
	rep := &out.Report
	rep.Errors, rep.Warnings = []string{}, []string{}
	certPEM, keyPEM = normalizePEM(certPEM), normalizePEM(keyPEM)
	out.KeyPEM = keyPEM
	certs := parseCertBlocks(certPEM)
	if len(certs) == 0 {
		rep.Errors = append(rep.Errors, missingCertMessage(certPEM))
		return out
	}
	if maxChain > 0 && len(certs) > maxChain {
		rep.ChainLength = len(certs)
		rep.Errors = append(rep.Errors, fmt.Sprintf("the chain has %d certificates, at most %d are allowed", len(certs), maxChain))
		return out
	}
	// A block that does not parse would otherwise vanish from the served chain unnoticed.
	if strings.Count(certPEM, "-----BEGIN CERTIFICATE-----")+strings.Count(certPEM, "-----BEGIN TRUSTED CERTIFICATE-----") != len(certs) {
		rep.Errors = append(rep.Errors, "a certificate in the chain is damaged or cut off: paste the whole PEM file again")
	}
	certs = uniqueCerts(certs)
	priv, keyErr := parseLibraryKey(keyPEM)
	if keyErr != "" {
		rep.Errors = append(rep.Errors, keyErr)
	}
	ordered, leafFound := orderChain(certs, priv)
	leaf := ordered[0]
	out.Leaf = leaf
	rep.ChainLength = len(ordered)
	for i := range ordered {
		if ordered[i] != certs[i] {
			rep.ChainReordered = true
			rep.Warnings = append(rep.Warnings, "the chain was not in leaf to root order and was reordered")
			break
		}
	}
	if priv != nil && !leafFound {
		rep.Errors = append(rep.Errors, "the private key does not match any certificate in the chain")
	}
	rep.KeyMatches = priv != nil && leafFound
	var chain bytes.Buffer
	for _, c := range ordered {
		_ = pem.Encode(&chain, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	out.ChainPEM = chain.String()
	if rep.KeyMatches {
		// The same check the ingress loader runs, so an accepted pair always loads.
		if _, err := tls.X509KeyPair(chain.Bytes(), []byte(keyPEM)); err != nil {
			rep.KeyMatches = false
			rep.Errors = append(rep.Errors, "the certificate and key do not load as a TLS pair")
		}
	}

	describeLeaf(rep, leaf, now, warnDays)
	warnExtraCerts(rep, ordered)
	verifyTrust(rep, leaf, ordered[1:], now, extraRoots)
	return out
}

func describeLeaf(rep *LibraryCertReport, leaf *x509.Certificate, now time.Time, warnDays int) {
	sum := sha256.Sum256(leaf.Raw)
	rep.Fingerprint = hex.EncodeToString(sum[:])
	rep.Subject, rep.Issuer = leaf.Subject.CommonName, leaf.Issuer.CommonName
	rep.NotBefore, rep.NotAfter = leaf.NotBefore.UTC(), leaf.NotAfter.UTC()
	rep.DaysLeft = int(math.Floor(leaf.NotAfter.Sub(now).Hours() / 24))
	rep.SANs = LibraryCertNames(leaf)
	switch {
	case now.After(leaf.NotAfter):
		rep.Expired = true
		rep.Errors = append(rep.Errors, "the certificate has expired")
	case now.Before(leaf.NotBefore):
		rep.Errors = append(rep.Errors, "the certificate is not valid yet")
	case warnDays > 0 && leaf.NotAfter.Sub(now) < time.Duration(warnDays)*24*time.Hour:
		rep.ExpiresSoon = true
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("the certificate expires in %d days", rep.DaysLeft))
	}
	if len(rep.SANs) == 0 {
		rep.Errors = append(rep.Errors, "the certificate names no DNS host (subject alternative names are empty)")
	}
	for _, n := range rep.SANs {
		if !usableName(n) {
			rep.Errors = append(rep.Errors, fmt.Sprintf("the certificate name %q is not usable: a wildcard must be one leading \"*.\" label, as in *.example.com", n))
		}
	}
	if leaf.KeyUsage != 0 && leaf.KeyUsage&(x509.KeyUsageDigitalSignature|x509.KeyUsageKeyEncipherment) == 0 {
		rep.Warnings = append(rep.Warnings, "the certificate key usage allows neither digitalSignature nor keyEncipherment, so browsers may refuse it")
	}
	rep.KeyAlgorithm, rep.KeyBits = keyInfo(leaf.PublicKey)
	if rep.KeyAlgorithm == "Ed25519" {
		rep.Errors = append(rep.Errors, "browsers cannot use Ed25519 server certificates; use ECDSA P-256 or RSA")
	}
	if rep.KeyAlgorithm == "RSA" && rep.KeyBits < minRSABits {
		rep.WeakKey = true
		rep.Errors = append(rep.Errors, fmt.Sprintf("the RSA key is %d bits, at least %d are required", rep.KeyBits, minRSABits))
	}
	if rep.KeyAlgorithm == "ECDSA" && rep.KeyBits < minECDSABits {
		rep.WeakKey = true
		rep.Errors = append(rep.Errors, fmt.Sprintf("the ECDSA curve is %d bits, at least %d are required", rep.KeyBits, minECDSABits))
	}
	if leaf.IsCA || leaf.KeyUsage&x509.KeyUsageCertSign != 0 {
		// openssl req -x509 marks self-signed certificates CA:TRUE by default; accept
		// those when they name hosts, as the per-domain upload does.
		if selfSigned(leaf) && len(rep.SANs) > 0 {
			rep.Warnings = append(rep.Warnings, "the certificate is self-signed and marked as a CA; it is served as is, and clients must trust it directly")
		} else {
			rep.Errors = append(rep.Errors, "the certificate is a CA certificate; upload the server certificate it issued instead")
		}
	}
	switch leaf.SignatureAlgorithm {
	case x509.SHA1WithRSA, x509.ECDSAWithSHA1, x509.DSAWithSHA1, x509.MD5WithRSA, x509.MD2WithRSA:
		rep.SHA1Signature = true
		rep.Warnings = append(rep.Warnings, "the certificate is signed with SHA-1 or older, which browsers reject")
	}
	if len(leaf.ExtKeyUsage) > 0 && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) && !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageAny) {
		rep.MissingServerAuth = true
		rep.Errors = append(rep.Errors, "the certificate is not allowed for TLS servers (no serverAuth extended key usage)")
	}
}

func verifyTrust(rep *LibraryCertReport, leaf *x509.Certificate, rest []*x509.Certificate, now time.Time, extraRoots *x509.CertPool) {
	inter := x509.NewCertPool()
	for _, c := range rest {
		inter.AddCert(c)
	}
	opts := x509.VerifyOptions{Intermediates: inter, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	// Report trust separately from the leaf's validity window and key usage.
	switch {
	case leaf.NotAfter.Before(now):
		opts.CurrentTime = leaf.NotAfter.Add(-time.Minute)
	case leaf.NotBefore.After(now):
		opts.CurrentTime = leaf.NotBefore.Add(time.Minute)
	}
	if rep.MissingServerAuth {
		opts.KeyUsages = []x509.ExtKeyUsage{x509.ExtKeyUsageAny}
	}
	_, err := leaf.Verify(opts)
	if err != nil && extraRoots != nil {
		opts.Roots = extraRoots
		_, err = leaf.Verify(opts)
	}
	if err == nil {
		rep.Trusted = true
	}
	expired := false
	for _, c := range rest {
		if !now.After(c.NotAfter) {
			continue
		}
		expired = true
		msg := fmt.Sprintf("the intermediate certificate %q in the chain expired on %s", c.Subject.CommonName, c.NotAfter.UTC().Format(time.DateOnly))
		if err == nil {
			rep.Warnings = append(rep.Warnings, msg+": remove it from the chain")
		} else {
			rep.Errors = append(rep.Errors, msg+": replace it with the current one from your CA")
		}
	}
	if err == nil {
		return
	}
	rep.TrustProblem = "the chain does not lead to a trusted root; clients that do not trust the issuing CA will warn"
	if !expired {
		rep.Warnings = append(rep.Warnings, rep.TrustProblem)
	}
}

// warnExtraCerts names chain entries that signed nothing else in the upload.
func warnExtraCerts(rep *LibraryCertReport, ordered []*x509.Certificate) {
	for _, c := range ordered[1:] {
		signed := slices.ContainsFunc(ordered, func(d *x509.Certificate) bool {
			return !d.Equal(c) && bytes.Equal(d.RawIssuer, c.RawSubject) && d.CheckSignatureFrom(c) == nil
		})
		if !signed {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("the certificate %q does not belong to this chain and is still served with it", c.Subject.CommonName))
		}
	}
}

// usableName reports whether a certificate name is a host or a single label wildcard.
func usableName(n string) bool {
	if !strings.Contains(n, "*") {
		return true
	}
	base, ok := strings.CutPrefix(n, "*.")
	return ok && base != "" && !strings.HasPrefix(base, ".") && !strings.Contains(base, "*")
}

// LibraryCertNames is the leaf's DNS names, lowercased and deduplicated.
func LibraryCertNames(leaf *x509.Certificate) []string {
	names := make([]string, 0, len(leaf.DNSNames))
	for _, n := range leaf.DNSNames {
		n = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
		if n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

func parseCertBlocks(certPEM string) []*x509.Certificate {
	var out []*x509.Certificate
	rest := []byte(certPEM)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return out
		}
		der, ok := certificateDER(block)
		if !ok {
			continue
		}
		if c, err := x509.ParseCertificate(der); err == nil {
			out = append(out, c)
		}
	}
}

// uniqueCerts drops repeats, as when the full chain is pasted into both fields.
func uniqueCerts(certs []*x509.Certificate) []*x509.Certificate {
	out := certs[:0:0]
	for _, c := range certs {
		if !slices.ContainsFunc(out, c.Equal) {
			out = append(out, c)
		}
	}
	return out
}

// parseLibraryKey returns the signer or a fixed problem string.
func parseLibraryKey(keyPEM string) (crypto.Signer, string) {
	rest := []byte(keyPEM)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, missingKeyMessage(keyPEM)
		}
		if !strings.HasSuffix(block.Type, "PRIVATE KEY") {
			continue
		}
		if block.Type == "OPENSSH PRIVATE KEY" {
			return nil, hintOpenSSH
		}
		if strings.Contains(block.Type, "ENCRYPTED") || block.Headers["Proc-Type"] != "" {
			return nil, "the private key is encrypted: decrypt it before uploading"
		}
		if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			if s, ok := k.(crypto.Signer); ok {
				return s, ""
			}
		}
		if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
			return k, ""
		}
		if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
			return k, ""
		}
		return nil, "the private key could not be parsed"
	}
}

// orderChain puts the certificate matching priv first and follows issuers
// from it; certificates outside that path keep their order at the end.
func orderChain(certs []*x509.Certificate, priv crypto.Signer) ([]*x509.Certificate, bool) {
	leafIdx, found := -1, false
	if priv != nil {
		type equaler interface{ Equal(crypto.PublicKey) bool }
		for i, c := range certs {
			if pub, ok := c.PublicKey.(equaler); ok && pub.Equal(priv.Public()) {
				leafIdx, found = i, true
				break
			}
		}
	}
	if leafIdx < 0 {
		leafIdx = 0
		for i, c := range certs {
			if !c.IsCA {
				leafIdx = i
				break
			}
		}
	}
	used := make([]bool, len(certs))
	ordered := []*x509.Certificate{certs[leafIdx]}
	used[leafIdx] = true
	for cur := certs[leafIdx]; !bytes.Equal(cur.RawIssuer, cur.RawSubject); {
		next := -1
		for i, c := range certs {
			if !used[i] && bytes.Equal(c.RawSubject, cur.RawIssuer) && cur.CheckSignatureFrom(c) == nil {
				next = i
				break
			}
		}
		if next < 0 {
			break
		}
		used[next] = true
		ordered = append(ordered, certs[next])
		cur = certs[next]
	}
	for i, c := range certs {
		if !used[i] {
			ordered = append(ordered, c)
		}
	}
	return ordered, found
}

func keyInfo(pub crypto.PublicKey) (string, int) {
	switch k := pub.(type) {
	case *rsa.PublicKey:
		return "RSA", k.N.BitLen()
	case *ecdsa.PublicKey:
		return "ECDSA", k.Curve.Params().BitSize
	case ed25519.PublicKey:
		return "Ed25519", 256
	}
	return "unknown", 0
}

// selfSigned reports whether the certificate names itself as issuer and its own
// key verifies its signature.
func selfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawIssuer, c.RawSubject) && c.CheckSignatureFrom(c) == nil
}
