package diagbundle

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// DefaultMaxMB is the size cap when no runtime setting supplies one.
const DefaultMaxMB = 50

// ErrTooLarge means the redacted contents passed the size cap.
var ErrTooLarge = errors.New("diagnostics bundle is over the size limit")

// File is one entry. Text, when set, is redacted as free text; otherwise Data is redacted as JSON.
type File struct {
	Name string
	Data any
	Text string
	// Raw is written as is, unredacted: binary content the caller has already access gated.
	Raw []byte
}

// Options describes one bundle.
type Options struct {
	Files    []File
	Failures []string
	// Token is the caller's own token; a literal copy is masked wherever it appears.
	Token string
	Now   time.Time
	// MaxBytes caps the uncompressed size; zero or less means no cap.
	MaxBytes int64
}

// Write writes a redacted zip. A section that fails is noted in errors.txt so a partial bundle still helps.
func Write(w io.Writer, o Options) error {
	// ref: 0fe1470a85c3
	zw := zip.NewWriter(w)
	var total int64
	add := func(name string, body []byte) error {
		if o.MaxBytes > 0 && (int64(len(body)) > o.MaxBytes || total+int64(len(body)) > o.MaxBytes) {
			return ErrTooLarge
		}
		total += int64(len(body))
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: o.Now})
		if err != nil {
			return err
		}
		_, err = f.Write(body)
		return err
	}
	failures := o.Failures
	for _, bf := range o.Files {
		body, err := render(bf, o.Token)
		if err != nil {
			failures = append(failures, bf.Name+": "+err.Error())
			continue
		}
		if err := add(bf.Name, body); err != nil {
			return err
		}
	}
	if len(failures) > 0 {
		// Failure text can echo a URL or header, so it goes through the same masking.
		text := RedactText(strings.ReplaceAll(strings.Join(failures, "\n"), tokenOrNever(o.Token), Redacted))
		if err := add("errors.txt", []byte(text+"\n")); err != nil {
			return err
		}
	}
	return zw.Close()
}

func render(f File, token string) ([]byte, error) {
	if f.Raw != nil {
		return f.Raw, nil
	}
	if f.Text != "" {
		t := f.Text
		if token != "" {
			t = strings.ReplaceAll(t, token, Redacted)
		}
		return []byte(RedactText(t)), nil
	}
	tree, err := toTree(f.Data)
	if err != nil {
		return nil, err
	}
	body, err := json.MarshalIndent(RedactTree(tree, token), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// tokenOrNever keeps strings.ReplaceAll from matching everywhere when there is no token.
func tokenOrNever(token string) string {
	if token == "" {
		return "\x00"
	}
	return token
}
