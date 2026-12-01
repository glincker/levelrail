package commitsig

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func signCommit(t *testing.T, signer ssh.Signer, body string) string {
	t.Helper()
	h := sha512.Sum512([]byte(body))
	data := []byte(sshMagic)
	data = append(data, putString([]byte(sshNamespace))...)
	data = append(data, putString(nil)...)
	data = append(data, putString([]byte("sha512"))...)
	data = append(data, putString(h[:])...)
	sig, err := signer.Sign(rand.Reader, data)
	if err != nil {
		t.Fatal(err)
	}
	sigBlob := append(putString([]byte(sig.Format)), putString(sig.Blob)...)
	blob := append([]byte(sshMagic), 0, 0, 0, 1)
	blob = append(blob, putString(signer.PublicKey().Marshal())...)
	blob = append(blob, putString([]byte(sshNamespace))...)
	blob = append(blob, putString(nil)...)
	blob = append(blob, putString([]byte("sha512"))...)
	blob = append(blob, putString(sigBlob)...)
	armor := pemBegin + "\n" + base64.StdEncoding.EncodeToString(blob) + "\n" + pemEnd
	head, msg, _ := strings.Cut(body, "\n\n")
	return head + "\ngpgsig " + strings.ReplaceAll(armor, "\n", "\n ") + "\n\n" + msg
}

func newSigner(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s, string(ssh.MarshalAuthorizedKey(s.PublicKey()))
}

func TestCheckAllowRefuseUnknownKey(t *testing.T) {
	body := "tree abc\nauthor a <a@x> 1 +0000\ncommitter a <a@x> 1 +0000\n\nmessage\n"
	signer, authorized := newSigner(t)
	_, otherKey := newSigner(t)
	signed := signCommit(t, signer, body)

	if got := Check([]byte(signed), []string{authorized}); got != OutcomeAllowed {
		t.Fatalf("allowed commit = %s", got)
	}
	if got := Check([]byte(body), []string{authorized}); got != OutcomeUnsigned {
		t.Fatalf("unsigned commit = %s", got)
	}
	if got := Check([]byte(signed), []string{otherKey}); got != OutcomeUnknownKey {
		t.Fatalf("unknown key = %s", got)
	}
	tampered := strings.Replace(signed, "message", "changed", 1)
	if got := Check([]byte(tampered), []string{authorized}); got != OutcomeBad {
		t.Fatalf("tampered = %s", got)
	}
}
