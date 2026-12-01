// Package commitsig checks the SSH signature of a raw git commit object
// against an allowed key list, locally, without trusting a provider's
// "verified" flag.
package commitsig

import (
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Outcome of one check. Fixed strings so they are safe to log and show.
const (
	OutcomeAllowed    = "allowed"
	OutcomeUnsigned   = "unsigned"
	OutcomeUnknownKey = "unknown_key"
	OutcomeBad        = "bad_signature"
	OutcomeUnsupport  = "unsupported_format"
)

const (
	sshMagic     = "SSHSIG"
	sshNamespace = "git"
	sigHeader    = "gpgsig "
	pemBegin     = "-----BEGIN SSH SIGNATURE-----"
	pemEnd       = "-----END SSH SIGNATURE-----"
)

// Check verifies commit (the raw object body, header lines then message)
// against allowedKeys, authorized_keys formatted lines.
func Check(commit []byte, allowedKeys []string) string {
	payload, armored, ok := splitSignature(string(commit))
	if !ok {
		return OutcomeUnsigned
	}
	if !strings.HasPrefix(strings.TrimSpace(armored), pemBegin) {
		return OutcomeUnsupport
	}
	blob, err := decodeArmor(armored)
	if err != nil {
		return OutcomeBad
	}
	pub, sig, hashAlg, err := parseBlob(blob)
	if err != nil {
		return OutcomeBad
	}
	if hashAlg != "sha512" && hashAlg != "sha256" {
		return OutcomeUnsupport
	}
	if !allowed(pub, allowedKeys) {
		return OutcomeUnknownKey
	}
	signed := signedData(payload, hashAlg)
	if err := pub.Verify(signed, sig); err != nil {
		return OutcomeBad
	}
	return OutcomeAllowed
}

func allowed(pub ssh.PublicKey, lines []string) bool {
	want := pub.Marshal()
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(l))
		if err == nil && string(k.Marshal()) == string(want) {
			return true
		}
	}
	return false
}

// splitSignature removes the gpgsig header (with its continuation lines)
// and returns the commit without it plus the signature text.
func splitSignature(c string) (payload, sig string, ok bool) {
	head, msg, found := strings.Cut(c, "\n\n")
	if !found {
		return "", "", false
	}
	var keep, sigLines []string
	in := false
	for _, ln := range strings.Split(head, "\n") {
		switch {
		case strings.HasPrefix(ln, sigHeader):
			in = true
			sigLines = append(sigLines, strings.TrimPrefix(ln, sigHeader))
		case in && strings.HasPrefix(ln, " "):
			sigLines = append(sigLines, ln[1:])
		default:
			in = false
			keep = append(keep, ln)
		}
	}
	if len(sigLines) == 0 {
		return "", "", false
	}
	return strings.Join(keep, "\n") + "\n\n" + msg, strings.Join(sigLines, "\n"), true
}

func decodeArmor(s string) ([]byte, error) {
	var b strings.Builder
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" || ln == pemBegin || ln == pemEnd {
			continue
		}
		b.WriteString(ln)
	}
	return base64.StdEncoding.DecodeString(b.String())
}

func readString(b []byte) (val, rest []byte, err error) {
	if len(b) < 4 {
		return nil, nil, errors.New("short")
	}
	n := int(binary.BigEndian.Uint32(b))
	if n < 0 || len(b) < 4+n {
		return nil, nil, errors.New("short")
	}
	return b[4 : 4+n], b[4+n:], nil
}

func parseBlob(b []byte) (ssh.PublicKey, *ssh.Signature, string, error) {
	if len(b) < len(sshMagic)+4 || string(b[:len(sshMagic)]) != sshMagic {
		return nil, nil, "", errors.New("magic")
	}
	b = b[len(sshMagic)+4:]
	keyBlob, b, err := readString(b)
	if err != nil {
		return nil, nil, "", err
	}
	ns, b, err := readString(b)
	if err != nil || string(ns) != sshNamespace {
		return nil, nil, "", errors.New("namespace")
	}
	if _, b, err = readString(b); err != nil {
		return nil, nil, "", err
	}
	alg, b, err := readString(b)
	if err != nil {
		return nil, nil, "", err
	}
	sigBlob, _, err := readString(b)
	if err != nil {
		return nil, nil, "", err
	}
	pub, err := ssh.ParsePublicKey(keyBlob)
	if err != nil {
		return nil, nil, "", err
	}
	format, rest, err := readString(sigBlob)
	if err != nil {
		return nil, nil, "", err
	}
	data, _, err := readString(rest)
	if err != nil {
		return nil, nil, "", err
	}
	return pub, &ssh.Signature{Format: string(format), Blob: data}, string(alg), nil
}

func putString(s []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(s))) //nolint:gosec // lengths here are small
	return append(out, s...)
}

func signedData(payload, hashAlg string) []byte {
	var sum []byte
	if hashAlg == "sha512" {
		h := sha512.Sum512([]byte(payload))
		sum = h[:]
	} else {
		sum = sha256Sum([]byte(payload))
	}
	out := []byte(sshMagic)
	out = append(out, putString([]byte(sshNamespace))...)
	out = append(out, putString(nil)...)
	out = append(out, putString([]byte(hashAlg))...)
	return append(out, putString(sum)...)
}
