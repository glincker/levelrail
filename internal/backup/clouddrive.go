package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// Cloud drive providers; the stored endpoint is the scheme, the bucket is the folder name.
const (
	CloudGDrive   = "gdrive"
	CloudDropbox  = "dropbox"
	CloudOneDrive = "onedrive"

	// CloudNoSecret is stored for public OAuth clients, which have no client secret.
	CloudNoSecret = "public-client"

	cloudAttempts     = 3
	cloudChunkUnit    = 320 << 10 // OneDrive and Google both require multiples of this.
	cloudMaxResponse  = 8 << 20
	cloudTokenLeeway  = time.Minute
	cloudSlashEncoded = "~~"
)

var cloudBackoff = 500 * time.Millisecond

// ErrCloudAuth means the stored refresh token no longer works and the target must be reconnected.
var ErrCloudAuth = errors.New("backup: the cloud drive sign-in expired or was revoked, connect the target again")

// ErrCloudPending means the user has not finished signing in yet.
var ErrCloudPending = errors.New("backup: waiting for the sign-in to be approved")

// CloudSettings are the live cloud drive tunables.
type CloudSettings struct {
	ChunkSize     int64
	Request, Idle time.Duration
	MaxEntries    int
}

func defaultCloudSettings() CloudSettings {
	// ref: 89f0e6db8f29
	return CloudSettings{ChunkSize: 10 << 20, Request: 2 * time.Minute, Idle: time.Minute, MaxEntries: 100000}
}

var (
	cloudSource     atomic.Pointer[func() CloudSettings]
	cloudTokenSaver atomic.Pointer[func(ctx context.Context, targetID, refreshToken string)]
	cloudTokens     sync.Map
)

// SetCloudSource makes cloud drive targets follow live settings.
func SetCloudSource(f func() CloudSettings) { cloudSource.Store(&f) }

// SetCloudTokenSaver persists a rotated refresh token.
func SetCloudTokenSaver(f func(ctx context.Context, targetID, refreshToken string)) {
	cloudTokenSaver.Store(&f)
}

func cloudSettings() CloudSettings {
	if f := cloudSource.Load(); f != nil {
		return (*f)()
	}
	return defaultCloudSettings()
}

// CloudEndpoint is the stored endpoint of a cloud drive target.
func CloudEndpoint(provider string) string {
	switch provider {
	case CloudGDrive:
		return store.GDriveEndpointScheme + "drive"
	case CloudDropbox:
		return store.DropboxEndpointScheme + "app"
	case CloudOneDrive:
		return store.OneDriveEndpointScheme + "approot"
	}
	return ""
}

// CloudProvider names the cloud drive behind a stored endpoint, or "".
func CloudProvider(endpoint string) string {
	for _, p := range []string{CloudGDrive, CloudDropbox, CloudOneDrive} {
		if strings.HasPrefix(endpoint, p+"+") {
			return p
		}
	}
	return ""
}

// IsCloudDrive reports whether the destination is a consumer cloud drive.
func (d Destination) IsCloudDrive() bool { return CloudProvider(d.Endpoint) != "" }

type cloudDrive interface {
	upload(ctx context.Context, key string, r io.Reader) error
	download(ctx context.Context, key string) (io.ReadCloser, error)
	remove(ctx context.Context, key string) error
	list(ctx context.Context, prefix string) ([]RemoteObject, error)
}

func newCloudDrive(dest Destination) (cloudDrive, error) {
	c := &cloudClient{dest: dest, provider: CloudProvider(dest.Endpoint), http: cloudHTTPClient(), set: cloudSettings()}
	if dest.RefreshToken == "" || dest.AccessKeyID == "" {
		return nil, ErrCloudAuth
	}
	switch c.provider {
	case CloudGDrive:
		return &gDrive{cloudClient: c}, nil
	case CloudDropbox:
		return &dropbox{cloudClient: c}, nil
	case CloudOneDrive:
		return &oneDrive{cloudClient: c}, nil
	}
	return nil, errors.New("backup: unknown cloud drive")
}

// cloudHTTPClient refuses private addresses and never follows redirects with the token attached.
func cloudHTTPClient() *http.Client {
	c := netguard.NewClient()
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return http.ErrUseLastResponse
		}
		if req.URL.Host != via[0].URL.Host {
			req.Header.Del("Authorization")
		}
		return nil
	}
	return c
}

type cloudClient struct {
	dest     Destination
	provider string
	http     *http.Client
	set      CloudSettings
}

// folder is the path-safe folder name inside the drive.
func (c *cloudClient) folder() string { return strings.Trim(c.dest.Bucket, "/") }

// flatName keeps every key in one folder; slashes are not allowed in drive file names.
func flatName(key string) string { return strings.ReplaceAll(key, "/", cloudSlashEncoded) }

func keyFromName(name string) string { return strings.ReplaceAll(name, cloudSlashEncoded, "/") }

type cachedToken struct {
	access  string
	expires time.Time
}

func (c *cloudClient) tokenCacheKey() string {
	sum := sha256.Sum256([]byte(c.provider + "\x00" + c.dest.AccessKeyID + "\x00" + c.dest.RefreshToken))
	return hex.EncodeToString(sum[:])
}

func (c *cloudClient) token(ctx context.Context) (string, error) {
	k := c.tokenCacheKey()
	if v, ok := cloudTokens.Load(k); ok {
		if t, ok := v.(cachedToken); ok && time.Now().Before(t.expires) {
			return t.access, nil
		}
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.dest.RefreshToken}, "client_id": {c.dest.AccessKeyID}}
	if s := c.dest.SecretAccessKey; s != "" && s != CloudNoSecret {
		form.Set("client_secret", s)
	}
	tok, err := postToken(ctx, c.http, c.set.Request, cloudTokenURL(c.provider), form)
	if err != nil {
		return "", err
	}
	cloudTokens.Store(k, cachedToken{access: tok.AccessToken, expires: time.Now().Add(time.Duration(tok.ExpiresIn)*time.Second - cloudTokenLeeway)})
	if tok.RefreshToken != "" && tok.RefreshToken != c.dest.RefreshToken && c.dest.TargetID != "" {
		if save := cloudTokenSaver.Load(); save != nil {
			(*save)(ctx, c.dest.TargetID, tok.RefreshToken)
		}
	}
	return tok.AccessToken, nil
}

type cloudCall struct {
	method, url string
	header      map[string]string
	body        []byte
	noAuth      bool // upload session URLs carry their own credential
	stream      bool // downloads get an idle deadline only
}

// send performs one authorised request and retries rate limits and server errors.
func (c *cloudClient) send(ctx context.Context, call cloudCall) (*http.Response, error) {
	var last error
	for attempt := 0; attempt < cloudAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * cloudBackoff):
			}
		}
		resp, err := c.once(ctx, call)
		if err != nil {
			last = err
			if errors.Is(err, ErrCloudAuth) || ctx.Err() != nil {
				break
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
			last = cloudStatusErr(c.provider, resp)
			continue
		}
		return resp, nil
	}
	return nil, last
}

func (c *cloudClient) once(ctx context.Context, call cloudCall) (*http.Response, error) {
	var cancel context.CancelFunc
	if call.stream || call.body != nil {
		ctx, cancel = context.WithCancel(ctx)
	} else {
		ctx, cancel = context.WithTimeout(ctx, c.set.Request)
	}
	var body io.Reader
	var stall *time.Timer
	if call.body != nil {
		stall = time.AfterFunc(c.set.Idle+c.set.Request, cancel)
		body = &stallReader{r: bytes.NewReader(call.body), timer: stall, idle: c.set.Idle + c.set.Request}
	}
	req, err := http.NewRequestWithContext(ctx, call.method, call.url, body)
	if err != nil {
		cancel()
		return nil, errors.New("backup: cloud drive: bad request URL")
	}
	req.ContentLength = int64(len(call.body))
	if call.body != nil && len(call.body) == 0 {
		req.Body = http.NoBody
	}
	for k, v := range call.header {
		req.Header.Set(k, v)
	}
	if !call.noAuth {
		tok, err := c.token(ctx)
		if err != nil {
			cancel()
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.http.Do(req)
	if stall != nil {
		stall.Stop()
	}
	if err != nil {
		cancel()
		// The URL may embed an upload credential, so it is dropped from the error.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return nil, fmt.Errorf("backup: %s: request failed: %w", c.provider, err)
	}
	resp.Body = newGuardedBody(resp.Body, cancel, c.set.Idle)
	return resp, nil
}

// decode sends a call, requires a 2xx answer and reads its JSON into out (nil to discard).
func (c *cloudClient) decode(ctx context.Context, call cloudCall, out any) error {
	resp, err := c.send(ctx, call)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return cloudStatusErr(c.provider, resp)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, cloudMaxResponse)).Decode(out); err != nil {
		return fmt.Errorf("backup: %s: read answer: %w", c.provider, err)
	}
	return nil
}

func (c *cloudClient) stream(ctx context.Context, call cloudCall) (io.ReadCloser, error) {
	call.stream = true
	resp, err := c.send(ctx, call)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, cloudStatusErr(c.provider, resp)
	}
	return resp.Body, nil
}

// cloudStatusErr reports the status only: provider bodies can echo request details.
func cloudStatusErr(provider string, resp *http.Response) error {
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrCloudAuth
	}
	return fmt.Errorf("backup: %s answered %d %s", provider, resp.StatusCode, http.StatusText(resp.StatusCode))
}

// chunkSize rounds the configured size down to what every provider accepts.
func (c *cloudClient) chunkSize() int {
	n := c.set.ChunkSize / cloudChunkUnit
	if n < 1 {
		n = 1
	}
	return int(n) * cloudChunkUnit
}

// cloudChunks calls send for each block; total is -1 until the last block is known.
func cloudChunks(ctx context.Context, r io.Reader, size int, send func(block []byte, offset, total int64) error) error {
	tr := newThrottledReader(ctx, r, currentUploadLimit())
	cur, next := make([]byte, size), make([]byte, size)
	n, done, err := fillBlock(tr, cur)
	if err != nil {
		return fmt.Errorf("backup: read upload stream: %w", err)
	}
	var offset int64
	for {
		m := 0
		if !done {
			if m, done, err = fillBlock(tr, next); err != nil {
				return fmt.Errorf("backup: read upload stream: %w", err)
			}
		}
		total := int64(-1)
		if m == 0 && done {
			total = offset + int64(n)
		}
		if err := send(cur[:n], offset, total); err != nil {
			return err
		}
		offset += int64(n)
		if total >= 0 {
			return nil
		}
		cur, next, n = next, cur, m
	}
}

func filterObjects(objs []RemoteObject, prefix string) []RemoteObject {
	out := objs[:0]
	for _, o := range objs {
		if strings.HasPrefix(o.Key, prefix) {
			out = append(out, o)
		}
	}
	return out
}

// probeCloud writes, reads back and deletes a tiny object.
func probeCloud(ctx context.Context, dest Destination) (TestReport, error) {
	d, err := newCloudDrive(dest)
	if err != nil {
		return TestReport{}, err
	}
	start := time.Now()
	key, want := fmt.Sprintf(".levelrail-probe-%d", start.UnixNano()), []byte("probe")
	_, cleanup := probeRemover(ctx, func(ctx context.Context) error { return d.remove(ctx, key) })
	defer cleanup()
	if err := d.upload(ctx, key, bytes.NewReader(want)); err != nil {
		return TestReport{}, fmt.Errorf("backup: probe write: %w", err)
	}
	rc, err := d.download(ctx, key)
	if err != nil {
		return TestReport{}, fmt.Errorf("backup: probe read: %w", err)
	}
	got, err := io.ReadAll(io.LimitReader(rc, 64))
	_ = rc.Close()
	if err != nil || !bytes.Equal(got, want) {
		return TestReport{}, errors.New("backup: probe read back different content")
	}
	return TestReport{OK: true, LatencyMs: time.Since(start).Milliseconds()}, nil
}
