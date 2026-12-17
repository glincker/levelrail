package ingress

import (
	"encoding/asn1"
	"encoding/pem"
	"strings"
	"unicode/utf8"
)

const (
	pemCertificate        = "CERTIFICATE"
	pemTrustedCertificate = "TRUSTED CERTIFICATE"

	hintPKCS12  = "this looks like a PFX or PKCS#12 file: convert it with openssl pkcs12 -in file.pfx -nodes -out bundle.pem, then upload the certificate and key from bundle.pem"
	hintP7B     = "this is a PKCS#7 (P7B) file: convert it with openssl pkcs7 -print_certs -in file.p7b -out chain.pem (add -inform der if the file is binary)"
	hintDERCert = "this looks like a binary DER certificate: convert it with openssl x509 -inform der -in cert.der -out cert.pem"
	hintDERKey  = "this looks like a binary DER private key: convert it with openssl pkey -inform der -in key.der -out key.pem"
	hintOpenSSH = "the private key is in OpenSSH format: convert a copy with ssh-keygen -p -m PKCS8 -f key.pem"
)

// normalizePEM repairs pastes that pem.Decode skips silently: byte order marks,
// escaped newlines copied from JSON, and indented lines. Base64 has no backslash or space.
func normalizePEM(s string) string {
	// ref: 4309ad785277
	s = strings.ReplaceAll(s, "\ufeff", "")
	if !strings.Contains(s, "-----BEGIN") {
		return s
	}
	if strings.Contains(s, `\n`) {
		s = strings.NewReplacer(`\r\n`, "\n", `\n`, "\n", `\r`, "").Replace(s)
		s = strings.Trim(strings.TrimSpace(s), `"'`)
	}
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

// certificateDER returns a block's certificate bytes. A TRUSTED CERTIFICATE block
// is the certificate followed by OpenSSL trust data, which is left out.
func certificateDER(block *pem.Block) ([]byte, bool) {
	switch block.Type {
	case pemCertificate:
		return block.Bytes, true
	case pemTrustedCertificate:
		var first asn1.RawValue
		if _, err := asn1.Unmarshal(block.Bytes, &first); err != nil {
			return nil, false
		}
		return first.FullBytes, true
	}
	return nil, false
}

// binaryHint names a binary upload. It survives JSON, which turns high bytes into U+FFFD.
func binaryHint(s, derHint string) string {
	if !strings.HasPrefix(s, "0") {
		return ""
	}
	head := s[:min(len(s), 64)]
	binary := !utf8.ValidString(head) || strings.ContainsFunc(head, func(r rune) bool {
		return r == utf8.RuneError || (r < 0x20 && r != '\n' && r != '\r' && r != '\t')
	})
	switch {
	case !binary:
		return ""
	case strings.Contains(head, "\x02\x01\x03"):
		return hintPKCS12
	case strings.Contains(head, "\r\x01\x07\x02"):
		return hintP7B
	}
	return derHint
}

func missingCertMessage(certPEM string) string {
	if h := binaryHint(certPEM, hintDERCert); h != "" {
		return h
	}
	switch {
	case strings.Contains(certPEM, "-----BEGIN PKCS7-----"):
		return hintP7B
	case strings.Contains(certPEM, "-----BEGIN CERTIFICATE-----"):
		return "the certificate is damaged or cut off: paste the whole PEM file again"
	case strings.Contains(certPEM, `-----BEGIN`) && !strings.Contains(certPEM, "\n"):
		return "the PEM text is on one line: paste the file with its line breaks"
	}
	return "no certificate found: paste the PEM certificate chain starting with -----BEGIN CERTIFICATE-----"
}

func missingKeyMessage(keyPEM string) string {
	if h := binaryHint(keyPEM, hintDERKey); h != "" {
		return h
	}
	return "no private key found: paste the unencrypted PEM private key"
}
