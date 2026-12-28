package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf16"
)

const (
	dropboxAPI     = "https://api.dropboxapi.com/2/files/"
	dropboxContent = "https://content.dropboxapi.com/2/files/"
)

// dropbox works inside the app folder of the operator's own app.
type dropbox struct{ *cloudClient }

func (d *dropbox) path(key string) string { return "/" + d.folder() + "/" + flatName(key) }

// dropboxArg encodes a header argument; Dropbox requires non-ASCII to be \u escaped.
func dropboxArg(v any) (string, error) {
	// ref: 603ec71f8f1d
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range string(raw) {
		switch {
		case r < 0x7f:
			b.WriteRune(r)
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String(), nil
}

func (d *dropbox) content(ctx context.Context, op string, arg any, block []byte, out any) error {
	a, err := dropboxArg(arg)
	if err != nil {
		return err
	}
	if block == nil {
		block = []byte{}
	}
	return d.decode(ctx, cloudCall{method: http.MethodPost, url: dropboxContent + op, body: block,
		header: map[string]string{"Dropbox-API-Arg": a, "Content-Type": "application/octet-stream"}}, out)
}

func (d *dropbox) rpc(ctx context.Context, op string, arg, out any) error {
	body, err := json.Marshal(arg)
	if err != nil {
		return err
	}
	return d.decode(ctx, cloudCall{method: http.MethodPost, url: dropboxAPI + op, body: body,
		header: map[string]string{"Content-Type": "application/json"}}, out)
}

func (d *dropbox) upload(ctx context.Context, key string, r io.Reader) error {
	var session struct {
		ID string `json:"session_id"`
	}
	if err := d.content(ctx, "upload_session/start", map[string]any{}, nil, &session); err != nil {
		return err
	}
	return cloudChunks(ctx, r, d.chunkSize(), func(block []byte, offset, total int64) error {
		cursor := map[string]any{"session_id": session.ID, "offset": offset}
		if total < 0 {
			return d.content(ctx, "upload_session/append_v2", map[string]any{"cursor": cursor}, block, nil)
		}
		return d.content(ctx, "upload_session/finish", map[string]any{"cursor": cursor,
			"commit": map[string]any{"path": d.path(key), "mode": "overwrite", "mute": true}}, block, nil)
	})
}

func (d *dropbox) download(ctx context.Context, key string) (io.ReadCloser, error) {
	a, err := dropboxArg(map[string]any{"path": d.path(key)})
	if err != nil {
		return nil, err
	}
	return d.stream(ctx, cloudCall{method: http.MethodPost, url: dropboxContent + "download", header: map[string]string{"Dropbox-API-Arg": a}})
}

func (d *dropbox) remove(ctx context.Context, key string) error {
	objs, err := d.list(ctx, key)
	if err != nil {
		return err
	}
	for _, o := range objs {
		if o.Key == key {
			return d.rpc(ctx, "delete_v2", map[string]any{"path": d.path(key)}, nil)
		}
	}
	return nil
}

func (d *dropbox) list(ctx context.Context, prefix string) ([]RemoteObject, error) {
	type page struct {
		Entries []struct {
			Tag  string `json:".tag"`
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"entries"`
		Cursor string `json:"cursor"`
		More   bool   `json:"has_more"`
	}
	body, err := json.Marshal(map[string]any{"path": "/" + d.folder()})
	if err != nil {
		return nil, err
	}
	call := cloudCall{method: http.MethodPost, url: dropboxAPI + "list_folder", body: body, header: map[string]string{"Content-Type": "application/json"}}
	resp, err := d.send(ctx, call)
	if err != nil {
		return nil, err
	}
	// A folder nothing was written to yet does not exist.
	if resp.StatusCode == http.StatusConflict {
		return nil, resp.Body.Close()
	}
	if resp.StatusCode/100 != 2 {
		return nil, cloudStatusErr(d.provider, resp)
	}
	var p page
	err = json.NewDecoder(io.LimitReader(resp.Body, cloudMaxResponse)).Decode(&p)
	_ = resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("backup: dropbox: read listing: %w", err)
	}
	var out []RemoteObject
	for {
		for _, e := range p.Entries {
			if e.Tag == "file" {
				out = append(out, RemoteObject{Key: keyFromName(e.Name), Size: e.Size})
			}
		}
		if len(out) > d.set.MaxEntries {
			return nil, fmt.Errorf("backup: dropbox: more than %d files", d.set.MaxEntries)
		}
		if !p.More {
			return filterObjects(out, prefix), nil
		}
		cursor := p.Cursor
		p = page{}
		if err := d.rpc(ctx, "list_folder/continue", map[string]any{"cursor": cursor}, &p); err != nil {
			return nil, err
		}
	}
}
