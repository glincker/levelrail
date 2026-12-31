package limadist

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrWebPage means a sign-in or block page came back where a file was expected.
var ErrWebPage = errors.New("this network answered with a web page instead of the file")

const sniffBytes = 512

// isWebPage judges by the first bytes, never by the content type header.
func isWebPage(head []byte) bool {
	// ref: 373555385881
	s := bytes.ToLower(bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), " \t\r\n"))
	for _, p := range []string{"<!doctype html", "<html", "<head", "<body", "<!--", "<meta", "<script"} {
		if bytes.HasPrefix(s, []byte(p)) {
			return true
		}
	}
	return false
}

func webPageError(host string) error {
	return fmt.Errorf("%w (from %s): open a browser, sign in to the network and try again, or set a mirror", ErrWebPage, host)
}

// CheckWebPage reports ErrWebPage when the downloaded file at path is a page. host is who served it.
func CheckWebPage(path, host string) error {
	f, err := os.Open(path) //nolint:gosec // a file we just downloaded
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	head, err := bufio.NewReader(f).Peek(sniffBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if isWebPage(head) {
		return webPageError(host)
	}
	return nil
}

// sniff returns the body with its first bytes still unread, or an error when they are a page.
func sniff(body io.Reader, host string) (io.Reader, error) {
	b := bufio.NewReaderSize(body, sniffBytes)
	// A short or cut answer still shows what it is, so the peek error is left to the copy.
	head, _ := b.Peek(sniffBytes)
	if isWebPage(head) {
		return nil, webPageError(host)
	}
	return b, nil
}
