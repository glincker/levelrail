package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	gDriveFiles     = "https://www.googleapis.com/drive/v3/files"
	gDriveUpload    = "https://www.googleapis.com/upload/drive/v3/files"
	gDriveFolderMIM = "application/vnd.google-apps.folder"
)

var errCloudNotFound = errors.New("backup: the object is not on the cloud drive")

// gDrive uses the drive.file scope, so it only ever sees files it created.
type gDrive struct {
	*cloudClient
	folderID string
}

type gDriveFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size string `json:"size"`
}

func gQuote(s string) string {
	// ref: 5e02d36bd58b
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "'", `\'`) + "'"
}

func (g *gDrive) search(ctx context.Context, q string) ([]gDriveFile, error) {
	var out []gDriveFile
	page := ""
	for {
		v := url.Values{"q": {q}, "fields": {"nextPageToken,files(id,name,size)"}, "pageSize": {"1000"}, "orderBy": {"createdTime desc"}}
		if page != "" {
			v.Set("pageToken", page)
		}
		var res struct {
			Next  string       `json:"nextPageToken"`
			Files []gDriveFile `json:"files"`
		}
		if err := g.decode(ctx, cloudCall{method: http.MethodGet, url: gDriveFiles + "?" + v.Encode()}, &res); err != nil {
			return nil, err
		}
		out = append(out, res.Files...)
		if len(out) > g.set.MaxEntries {
			return nil, fmt.Errorf("backup: gdrive: more than %d files", g.set.MaxEntries)
		}
		if res.Next == "" {
			return out, nil
		}
		page = res.Next
	}
}

// parent finds the target folder, creating it when create is set.
func (g *gDrive) parent(ctx context.Context, create bool) (string, error) {
	if g.folderID != "" {
		return g.folderID, nil
	}
	found, err := g.search(ctx, "name = "+gQuote(g.folder())+" and mimeType = "+gQuote(gDriveFolderMIM)+" and trashed = false")
	if err != nil {
		return "", err
	}
	if len(found) > 0 {
		g.folderID = found[0].ID
		return g.folderID, nil
	}
	if !create {
		return "", nil
	}
	body, err := json.Marshal(map[string]any{"name": g.folder(), "mimeType": gDriveFolderMIM})
	if err != nil {
		return "", err
	}
	var f gDriveFile
	if err := g.decode(ctx, cloudCall{method: http.MethodPost, url: gDriveFiles, body: body, header: map[string]string{"Content-Type": "application/json"}}, &f); err != nil {
		return "", err
	}
	g.folderID = f.ID
	return f.ID, nil
}

func (g *gDrive) named(ctx context.Context, key string) ([]gDriveFile, error) {
	dir, err := g.parent(ctx, false)
	if err != nil || dir == "" {
		return nil, err
	}
	return g.search(ctx, gQuote(dir)+" in parents and name = "+gQuote(flatName(key))+" and trashed = false")
}

func (g *gDrive) upload(ctx context.Context, key string, r io.Reader) error {
	dir, err := g.parent(ctx, true)
	if err != nil {
		return err
	}
	// Drive allows duplicate names, so an existing file is updated in place.
	old, err := g.named(ctx, key)
	if err != nil {
		return err
	}
	method, target, meta := http.MethodPost, gDriveUpload+"?uploadType=resumable", map[string]any{"name": flatName(key), "parents": []string{dir}}
	if len(old) > 0 {
		method, target, meta = http.MethodPatch, gDriveUpload+"/"+url.PathEscape(old[0].ID)+"?uploadType=resumable", map[string]any{}
	}
	body, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	resp, err := g.send(ctx, cloudCall{method: method, url: target, body: body, header: map[string]string{"Content-Type": "application/json; charset=UTF-8"}})
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return cloudStatusErr(g.provider, resp)
	}
	_ = resp.Body.Close()
	session := resp.Header.Get("Location")
	if session == "" {
		return errors.New("backup: gdrive: no upload session returned")
	}
	return cloudChunks(ctx, r, g.chunkSize(), func(block []byte, offset, total int64) error {
		return g.putChunk(ctx, session, block, offset, total)
	})
}

// putChunk resends whatever part of a block Drive says it has not committed.
func (g *gDrive) putChunk(ctx context.Context, session string, block []byte, offset, total int64) error {
	size := "*"
	if total >= 0 {
		size = strconv.FormatInt(total, 10)
	}
	end := offset + int64(len(block))
	for tries := 0; tries < cloudAttempts; tries++ {
		rng := fmt.Sprintf("bytes %d-%d/%s", offset, end-1, size)
		if len(block) == 0 {
			rng = "bytes */" + size
		}
		resp, err := g.send(ctx, cloudCall{method: http.MethodPut, url: session, body: block, header: map[string]string{"Content-Range": rng}})
		if err != nil {
			return err
		}
		if resp.StatusCode/100 == 2 {
			return resp.Body.Close()
		}
		if resp.StatusCode != http.StatusPermanentRedirect {
			return cloudStatusErr(g.provider, resp)
		}
		_ = resp.Body.Close()
		committed := offset
		if _, last, ok := strings.Cut(resp.Header.Get("Range"), "-"); ok {
			n, err := strconv.ParseInt(last, 10, 64)
			if err == nil {
				committed = n + 1
			}
		}
		if committed >= end && total < 0 {
			return nil
		}
		if committed > offset && committed < end {
			block, offset = block[committed-offset:], committed
		}
	}
	return errors.New("backup: gdrive: the upload did not advance")
}

func (g *gDrive) download(ctx context.Context, key string) (io.ReadCloser, error) {
	found, err := g.named(ctx, key)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errCloudNotFound
	}
	return g.stream(ctx, cloudCall{method: http.MethodGet, url: gDriveFiles + "/" + url.PathEscape(found[0].ID) + "?alt=media"})
}

func (g *gDrive) remove(ctx context.Context, key string) error {
	found, err := g.named(ctx, key)
	if err != nil {
		return err
	}
	for _, f := range found {
		if err := g.decode(ctx, cloudCall{method: http.MethodDelete, url: gDriveFiles + "/" + url.PathEscape(f.ID)}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (g *gDrive) list(ctx context.Context, prefix string) ([]RemoteObject, error) {
	dir, err := g.parent(ctx, false)
	if err != nil || dir == "" {
		return nil, err
	}
	files, err := g.search(ctx, gQuote(dir)+" in parents and trashed = false")
	if err != nil {
		return nil, err
	}
	out := make([]RemoteObject, 0, len(files))
	for _, f := range files {
		n, _ := strconv.ParseInt(f.Size, 10, 64)
		out = append(out, RemoteObject{Key: keyFromName(f.Name), Size: n})
	}
	return filterObjects(out, prefix), nil
}
