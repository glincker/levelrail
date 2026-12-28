package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const graphAppRoot = "https://graph.microsoft.com/v1.0/me/drive/special/approot"

// oneDrive works inside the app folder of the operator's own app.
type oneDrive struct{ *cloudClient }

func (o *oneDrive) item(key, action string) string {
	// ref: 223e5ecf76ab
	u := graphAppRoot + ":/" + url.PathEscape(o.folder()) + "/" + url.PathEscape(flatName(key))
	if action != "" {
		u += ":/" + action
	}
	return u
}

// upload spools to disk first: Graph upload sessions need the total size up front.
func (o *oneDrive) upload(ctx context.Context, key string, r io.Reader) error {
	tmp, err := os.CreateTemp("", "levelrail-onedrive-*")
	if err != nil {
		return fmt.Errorf("backup: onedrive: spool: %w", err)
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	total, err := io.Copy(tmp, r)
	if err != nil {
		return fmt.Errorf("backup: onedrive: spool: %w", err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("backup: onedrive: spool: %w", err)
	}
	if total == 0 {
		return o.decode(ctx, cloudCall{method: http.MethodPut, url: o.item(key, "content"), body: []byte{}}, nil)
	}
	body, err := json.Marshal(map[string]any{"item": map[string]any{"@microsoft.graph.conflictBehavior": "replace"}})
	if err != nil {
		return err
	}
	var session struct {
		URL string `json:"uploadUrl"`
	}
	if err := o.decode(ctx, cloudCall{method: http.MethodPost, url: o.item(key, "createUploadSession"), body: body,
		header: map[string]string{"Content-Type": "application/json"}}, &session); err != nil {
		return err
	}
	if !strings.HasPrefix(session.URL, "https://") {
		return errors.New("backup: onedrive: no upload session returned")
	}
	return cloudChunks(ctx, tmp, o.chunkSize(), func(block []byte, offset, _ int64) error {
		return o.decode(ctx, cloudCall{method: http.MethodPut, url: session.URL, body: block, noAuth: true,
			header: map[string]string{"Content-Range": fmt.Sprintf("bytes %d-%d/%d", offset, offset+int64(len(block))-1, total)}}, nil)
	})
}

func (o *oneDrive) download(ctx context.Context, key string) (io.ReadCloser, error) {
	return o.stream(ctx, cloudCall{method: http.MethodGet, url: o.item(key, "content")})
}

func (o *oneDrive) remove(ctx context.Context, key string) error {
	resp, err := o.send(ctx, cloudCall{method: http.MethodDelete, url: o.item(key, "")})
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusNotFound {
		return cloudStatusErr(o.provider, resp)
	}
	return resp.Body.Close()
}

func (o *oneDrive) list(ctx context.Context, prefix string) ([]RemoteObject, error) {
	next := graphAppRoot + ":/" + url.PathEscape(o.folder()) + ":/children?$select=name,size,file&$top=999"
	var out []RemoteObject
	for next != "" {
		resp, err := o.send(ctx, cloudCall{method: http.MethodGet, url: next})
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusNotFound {
			return nil, resp.Body.Close()
		}
		if resp.StatusCode/100 != 2 {
			return nil, cloudStatusErr(o.provider, resp)
		}
		var page struct {
			Value []struct {
				Name string    `json:"name"`
				Size int64     `json:"size"`
				File *struct{} `json:"file"`
			} `json:"value"`
			Next string `json:"@odata.nextLink"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, cloudMaxResponse)).Decode(&page)
		_ = resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("backup: onedrive: read listing: %w", err)
		}
		for _, v := range page.Value {
			if v.File != nil {
				out = append(out, RemoteObject{Key: keyFromName(v.Name), Size: v.Size})
			}
		}
		if len(out) > o.set.MaxEntries {
			return nil, fmt.Errorf("backup: onedrive: more than %d files", o.set.MaxEntries)
		}
		next = page.Next
		if next != "" && !strings.HasPrefix(next, "https://graph.microsoft.com/") {
			return nil, errors.New("backup: onedrive: unexpected next page address")
		}
	}
	return filterObjects(out, prefix), nil
}
