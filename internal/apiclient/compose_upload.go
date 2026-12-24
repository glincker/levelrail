package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
)

const contentTypeNDJSON = "application/x-ndjson"

// ComposeFolderDeploy is a compose project sent from a local folder.
type ComposeFolderDeploy struct {
	// ComposePath is relative to the folder; empty lets the server look for the usual names.
	ComposePath string            `json:"compose_path,omitempty"`
	Variables   map[string]string `json:"variables,omitempty"`

	// Archive is a gzip tar of Size bytes and Hash its hex SHA-256.
	Archive io.Reader `json:"-"`
	Size    int64     `json:"-"`
	Hash    string    `json:"-"`
	// Progress and Log may be nil.
	Progress func(sent int64)  `json:"-"`
	Log      func(line string) `json:"-"`
}

type composeUploadLine struct {
	Log    string          `json:"log"`
	Done   bool            `json:"done"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// DeployComposeFolder calls POST /api/v1/apps/{name}/compose/upload and reports build
// output as it arrives. It uses no overall timeout: ctx bounds the upload and the build.
func (c *Client) DeployComposeFolder(ctx context.Context, name string, d ComposeFolderDeploy) (ComposeStackDeploy, error) {
	// ref: b20ecb3b2c4c
	var out ComposeStackDeploy
	head, tail, contentType, err := composeUploadFrame(d)
	if err != nil {
		return out, err
	}
	path := "/api/v1/apps/" + PathEscape(name) + "/compose/upload"
	body := io.MultiReader(bytes.NewReader(head), &progressReader{r: d.Archive, fn: d.Progress}, bytes.NewReader(tail))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, body) //nolint:gosec // c.baseURL is the operator-supplied API target
	if err != nil {
		return out, fmt.Errorf("build request: %w", err)
	}
	req.ContentLength = int64(len(head)) + d.Size + int64(len(tail))
	req.Header.Set(headerContentType, contentType)
	req.Header.Set("Accept", contentTypeNDJSON)
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := (&http.Client{Transport: c.hc.Transport}).Do(req) //nolint:gosec // same target as above
	if err != nil {
		return out, fmt.Errorf("request POST %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get(headerContentType), contentTypeNDJSON) {
		last, err := readComposeUploadStream(resp.Body, d.Log)
		if err != nil {
			return out, err
		}
		resp.StatusCode, resp.Body = last.Status, io.NopCloser(bytes.NewReader(last.Body))
	}
	err = decodeResponse(resp, &out)
	return out, err
}

// composeUploadFrame builds the multipart bytes around the archive. The boundary comes from
// the archive hash, so a retry sends identical bytes and matches an approval held for it.
func composeUploadFrame(d ComposeFolderDeploy) (head, tail []byte, contentType string, err error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.SetBoundary(d.Hash); err != nil {
		return nil, nil, "", fmt.Errorf("build upload: %w", err)
	}
	request, err := json.Marshal(d)
	if err != nil {
		return nil, nil, "", fmt.Errorf("encode upload request: %w", err)
	}
	if err := mw.WriteField("request", string(request)); err != nil {
		return nil, nil, "", fmt.Errorf("build upload: %w", err)
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="archive"; filename="project.tar.gz"`)
	h.Set(headerContentType, "application/gzip")
	if _, err := mw.CreatePart(h); err != nil {
		return nil, nil, "", fmt.Errorf("build upload: %w", err)
	}
	split := buf.Len()
	if err := mw.Close(); err != nil {
		return nil, nil, "", fmt.Errorf("build upload: %w", err)
	}
	return buf.Bytes()[:split], buf.Bytes()[split:], mw.FormDataContentType(), nil
}

// readComposeUploadStream passes log lines on and returns the closing line, which holds the real status.
func readComposeUploadStream(r io.Reader, log func(string)) (composeUploadLine, error) {
	dec := json.NewDecoder(r)
	for {
		var line composeUploadLine
		if err := dec.Decode(&line); err != nil {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return line, fmt.Errorf("the connection ended before the deploy finished, check the app's status: %w", err)
		}
		if line.Done {
			return line, nil
		}
		if line.Log != "" && log != nil {
			log(line.Log)
		}
	}
}
