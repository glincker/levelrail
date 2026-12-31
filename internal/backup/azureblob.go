package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // Content-MD5 is the Blob service's transfer check, not a security primitive
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// AzureEndpointScheme prefixes the stored endpoint of an Azure Blob target; the rest is the Blob
// service URL. The bucket is the container, the key id the account name, the secret the account key.
const AzureEndpointScheme = store.AzureEndpointScheme

const (
	azureAPIVersionBlob = "2021-08-06"
	azureAttempts       = 3
	// Service limits: a blob holds 50000 blocks; the block size doubles every azureGrowEvery.
	azureMaxBlocks = 50000
	azureGrowEvery = 10000
	azurePageSize  = 1000
)

var azureBackoff = 300 * time.Millisecond

// Errors callers can match on.
var (
	ErrAzureBadEndpoint  = errors.New("backup: azure endpoint must be an https URL")
	ErrAzureBadContainer = errors.New("backup: azure container name must be 3 to 63 lowercase letters, digits or hyphens")
	ErrAzureBadKey       = errors.New("backup: azure account key must be the base64 key from the storage account")
	// ErrNotS3Destination is returned by flows that only speak S3 (WAL shipping, base backups, point in time restore).
	ErrNotS3Destination = errors.New("backup: this feature needs an S3 compatible destination, not Azure Blob")
)

// AzureSettings are the live Azure Blob tunables; the API layer feeds them from runtime settings.
type AzureSettings struct {
	AllowPrivate                 bool
	HeaderTimeout, Idle, Request time.Duration
	BlockSize, MaxResponse       int64
	MaxEntries                   int
}

func defaultAzureSettings() AzureSettings {
	// ref: 914f9f288de2
	return AzureSettings{HeaderTimeout: 30 * time.Second, Idle: time.Minute, Request: 2 * time.Minute,
		BlockSize: 8 << 20, MaxResponse: 8 << 20, MaxEntries: 100000}
}

var azureSource atomic.Pointer[func() AzureSettings]

// SetAzureSource makes Azure targets follow live settings; unset, the safe defaults apply.
func SetAzureSource(f func() AzureSettings) { azureSource.Store(&f) }

func azureSettings() AzureSettings {
	if f := azureSource.Load(); f != nil {
		return (*f)()
	}
	return defaultAzureSettings()
}

// IsAzure reports whether the destination is an Azure Blob container.
func (d Destination) IsAzure() bool { return strings.HasPrefix(d.Endpoint, AzureEndpointScheme) }

// AzureBaseURL turns a stored or submitted endpoint into the Blob service URL.
func AzureBaseURL(endpoint string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimPrefix(endpoint, AzureEndpointScheme))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, ErrAzureBadEndpoint
	}
	if u.Scheme == "http" && !azureSettings().AllowPrivate {
		return nil, ErrAzureBadEndpoint
	}
	u.User, u.RawQuery, u.Fragment, u.RawPath = nil, "", "", ""
	u.Path = path.Join("/", u.Path)
	return u, nil
}

// ValidateAzureHost refuses internal destinations unless the dedicated opt-in is on.
func ValidateAzureHost(ctx context.Context, endpoint string) error {
	u, err := AzureBaseURL(endpoint)
	if err != nil {
		return err
	}
	return validateEndpointHost(ctx, strings.ToLower(u.Hostname()), azureSettings().AllowPrivate, "Azure Blob")
}

// azureDialControl refuses blocked addresses at connect time, after name resolution.
func azureDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("backup: azure: parse dial address %q: %w", address, err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("backup: azure: parse dial address %q: %w", address, err)
	}
	if alwaysBlockedWebDAV(ip) {
		return fmt.Errorf("%w: %s (metadata and link-local addresses are never allowed)", netguard.ErrBlockedAddress, ip)
	}
	if !azureSettings().AllowPrivate && netguard.IsBlocked(ip) {
		return fmt.Errorf("%w: %s (enable the Azure Blob private network setting to allow it)", netguard.ErrBlockedAddress, ip)
	}
	if !azureSettings().AllowPrivate && netguard.OwnAddressRefused(address) {
		return fmt.Errorf("%w: %s is this server (set %s=true to allow)", netguard.ErrBlockedAddress, ip, netguard.AllowServerAddressEnv)
	}
	return nil
}

type azureBlob struct {
	base               *url.URL
	client             *http.Client
	account, container string
	key                []byte
	set                AzureSettings
}

func validAzureContainer(name string) bool {
	if len(name) < 3 || len(name) > 63 {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// ValidAzureContainer reports whether name is a legal Blob container name.
func ValidAzureContainer(name string) bool { return validAzureContainer(name) }

func newAzureBlob(dest Destination) (*azureBlob, error) {
	base, err := AzureBaseURL(dest.Endpoint)
	if err != nil {
		return nil, err
	}
	if !validAzureContainer(dest.Bucket) {
		return nil, ErrAzureBadContainer
	}
	// The decode error is dropped on purpose: it could quote part of the key.
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(dest.SecretAccessKey))
	if err != nil || len(key) == 0 || dest.AccessKeyID == "" {
		return nil, ErrAzureBadKey
	}
	c := netguard.NewClient()
	tr, ok := c.Transport.(*http.Transport)
	if !ok {
		return nil, errors.New("backup: azure transport unavailable")
	}
	set := azureSettings()
	tr.ResponseHeaderTimeout = set.HeaderTimeout
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: azureDialControl}
	tr.DialContext = netguard.LiveDial(dialer)
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &azureBlob{base: base, client: c, account: dest.AccessKeyID, container: dest.Bucket, key: key, set: set}, nil
}

// sign adds the Shared Key authorization header.
func (a *azureBlob) sign(req *http.Request) {
	var names []string
	for k := range req.Header {
		if l := strings.ToLower(k); strings.HasPrefix(l, "x-ms-") {
			names = append(names, l)
		}
	}
	slices.Sort(names)
	length := ""
	if req.ContentLength > 0 {
		length = strconv.FormatInt(req.ContentLength, 10)
	}
	var s strings.Builder
	// The empty fields are encoding, language, date and the conditional headers, which we never send.
	s.WriteString(req.Method + "\n\n\n" + length + "\n" + req.Header.Get("Content-MD5") + "\n" +
		req.Header.Get("Content-Type") + "\n\n\n\n\n\n\n")
	for _, n := range names {
		s.WriteString(n + ":" + req.Header.Get(n) + "\n")
	}
	s.WriteString("/" + a.account + req.URL.EscapedPath())
	q := req.URL.Query()
	params := make([]string, 0, len(q))
	for k := range q {
		params = append(params, k)
	}
	slices.Sort(params)
	for _, k := range params {
		s.WriteString("\n" + strings.ToLower(k) + ":" + strings.Join(q[k], ","))
	}
	mac := hmac.New(sha256.New, a.key)
	_, _ = mac.Write([]byte(s.String()))
	req.Header.Set("Authorization", "SharedKey "+a.account+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}

type azureRequest struct {
	method, blob string
	query        url.Values
	header       map[string]string
	body         []byte
}

// once sends one signed request. Blob reads get an idle deadline only, everything else an overall cap.
func (a *azureBlob) once(ctx context.Context, r azureRequest) (*http.Response, error) {
	var cancel context.CancelFunc
	if r.blob != "" && (r.method == http.MethodGet || r.method == http.MethodPut) {
		ctx, cancel = context.WithCancel(ctx)
	} else {
		ctx, cancel = context.WithTimeout(ctx, a.set.Request)
	}
	u := *a.base
	u.Path = path.Join(u.Path, a.container, r.blob)
	u.RawQuery = r.query.Encode()
	var body io.Reader
	var stall *time.Timer
	if r.body != nil {
		// A block upload that stops moving is cancelled, a slow one is left alone.
		stall = time.AfterFunc(a.set.Idle+a.set.HeaderTimeout, cancel)
		body = &stallReader{r: bytes.NewReader(r.body), timer: stall, idle: a.set.Idle + a.set.HeaderTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u.String(), body)
	if err != nil {
		cancel()
		return nil, err
	}
	req.ContentLength = int64(len(r.body))
	if r.body != nil && len(r.body) == 0 {
		req.Body = http.NoBody
	}
	req.Header.Set("x-ms-version", azureAPIVersionBlob)
	req.Header.Set("x-ms-date", time.Now().UTC().Format(http.TimeFormat))
	for k, v := range r.header {
		req.Header.Set(k, v)
	}
	a.sign(req)
	resp, err := a.client.Do(req)
	if stall != nil {
		stall.Stop()
	}
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = newGuardedBody(resp.Body, cancel, a.set.Idle)
	return resp, nil
}

type stallReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (s *stallReader) Read(p []byte) (int, error) {
	s.timer.Reset(s.idle)
	return s.r.Read(p)
}

// do retries transport errors, throttling and 5xx answers; every request here is safe to repeat.
func (a *azureBlob) do(ctx context.Context, r azureRequest) (*http.Response, error) {
	var last error
	for i := 0; i < azureAttempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(azureBackoff * time.Duration(i)):
			}
		}
		resp, err := a.once(ctx, r)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			last = azureStatusErr(r.method, resp)
			_ = resp.Body.Close()
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("backup: azure %s failed after %d attempts: %w", r.method, azureAttempts, last)
}

// azureStatusErr reports the status and service error code only; the body can echo request details.
func azureStatusErr(op string, resp *http.Response) error {
	code := resp.Header.Get("x-ms-error-code")
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("backup: azure %s: authentication rejected, check the account name and key (%s %s)", op, resp.Status, code)
	case code == "ContainerNotFound":
		return fmt.Errorf("backup: azure %s: the container does not exist, create it in the storage account first", op)
	}
	return fmt.Errorf("backup: azure %s: unexpected %s %s", op, resp.Status, code)
}

// expect runs a request, closes the body and requires the given status.
func (a *azureBlob) expect(ctx context.Context, op string, status int, r azureRequest) error {
	resp, err := a.do(ctx, r)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != status {
		return azureStatusErr(op, resp)
	}
	return nil
}

func validAzureBlobKey(key string) error {
	if key == "" || strings.ContainsAny(key, "\x00\\") {
		return errors.New("backup: azure blob name is empty or invalid")
	}
	for _, s := range strings.Split(key, "/") {
		if s == "" || s == "." || s == ".." {
			return errors.New("backup: azure blob name has an empty or relative segment")
		}
	}
	return nil
}

// fillBlock reads until buf is full or the stream ends cleanly. Any other error, including an
// unexpected EOF, is returned so a truncated dump is never committed.
func fillBlock(r io.Reader, buf []byte) (n int, done bool, err error) {
	for n < len(buf) {
		m, rerr := r.Read(buf[n:])
		n += m
		if rerr == io.EOF { //nolint:errorlint // only a bare EOF means the stream ended cleanly
			return n, true, nil
		}
		if rerr != nil {
			return n, false, rerr
		}
	}
	return n, false, nil
}

// Upload stages blocks and commits them at the end, so a partial object never appears under key.
// Each block carries its MD5, and the committed size and MD5 are read back.
func (a *azureBlob) Upload(ctx context.Context, key string, r io.Reader) error {
	if err := validAzureBlobKey(key); err != nil {
		return err
	}
	r = newThrottledReader(ctx, r, currentUploadLimit())
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return fmt.Errorf("backup: azure upload: %w", err)
	}
	whole := md5.New() //nolint:gosec // see import
	var list strings.Builder
	list.WriteString(`<?xml version="1.0" encoding="utf-8"?><BlockList>`)
	buf := make([]byte, a.set.BlockSize)
	var size int64
	for i := 0; ; i++ {
		if i > 0 && i%azureGrowEvery == 0 {
			buf = make([]byte, 2*len(buf))
		}
		n, done, err := fillBlock(r, buf)
		if err != nil {
			return fmt.Errorf("backup: azure upload: read: %w", err)
		}
		if n > 0 {
			if i >= azureMaxBlocks {
				return errors.New("backup: azure upload: object needs too many blocks, raise the Azure block size setting")
			}
			id := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "%s-%06d", hex.EncodeToString(nonce), i))
			sum := md5.Sum(buf[:n]) //nolint:gosec // see import
			if err := a.expect(ctx, "put block", http.StatusCreated, azureRequest{method: http.MethodPut, blob: key,
				query:  url.Values{"comp": {"block"}, "blockid": {id}},
				header: map[string]string{"Content-MD5": base64.StdEncoding.EncodeToString(sum[:])},
				body:   buf[:n]}); err != nil {
				return err
			}
			_, _ = whole.Write(buf[:n])
			size += int64(n)
			list.WriteString("<Latest>" + id + "</Latest>")
		}
		if done {
			break
		}
	}
	list.WriteString("</BlockList>")
	sum := base64.StdEncoding.EncodeToString(whole.Sum(nil))
	commitErr := a.expect(ctx, "commit", http.StatusCreated, azureRequest{method: http.MethodPut, blob: key,
		query:  url.Values{"comp": {"blocklist"}},
		header: map[string]string{"x-ms-blob-content-md5": sum, "Content-Type": "application/xml"},
		body:   []byte(list.String())})
	// Read back even after a failed commit: the answer may have been lost after it landed.
	gotSize, gotSum, err := a.head(context.WithoutCancel(ctx), key)
	if err == nil && gotSize == size && gotSum == sum {
		return nil
	}
	switch {
	case commitErr != nil:
		return commitErr
	case err != nil:
		return fmt.Errorf("backup: azure upload: read back: %w", err)
	}
	_ = a.Delete(context.WithoutCancel(ctx), key)
	return fmt.Errorf("backup: azure upload: stored object does not match what was sent (%d of %d bytes)", gotSize, size)
}

func (a *azureBlob) head(ctx context.Context, key string) (int64, string, error) {
	resp, err := a.do(ctx, azureRequest{method: http.MethodHead, blob: key})
	if err != nil {
		return 0, "", err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, "", azureStatusErr("head", resp)
	}
	return resp.ContentLength, resp.Header.Get("Content-MD5"), nil
}

// Download opens key for reading from offset, so a broken transfer can resume.
func (a *azureBlob) Download(ctx context.Context, key string, offset int64) (io.ReadCloser, error) {
	if err := validAzureBlobKey(key); err != nil {
		return nil, err
	}
	req, want := azureRequest{method: http.MethodGet, blob: key}, http.StatusOK
	if offset > 0 {
		req.header = map[string]string{"x-ms-range": "bytes=" + strconv.FormatInt(offset, 10) + "-"}
		want = http.StatusPartialContent
	}
	resp, err := a.do(ctx, req)
	if err != nil {
		return nil, err
	}
	// A 200 to a ranged read would silently restart from the beginning.
	if resp.StatusCode != want {
		_ = resp.Body.Close()
		return nil, azureStatusErr("get", resp)
	}
	return resp.Body, nil
}

// Delete removes key; an already missing blob counts as deleted.
func (a *azureBlob) Delete(ctx context.Context, key string) error {
	if err := validAzureBlobKey(key); err != nil {
		return err
	}
	resp, err := a.do(ctx, azureRequest{method: http.MethodDelete, blob: key,
		header: map[string]string{"x-ms-delete-snapshots": "include"}})
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted || resp.Header.Get("x-ms-error-code") == "BlobNotFound" {
		return nil
	}
	return azureStatusErr("delete", resp)
}

type azureListPage struct {
	Blobs []struct {
		Name string `xml:"Name"`
		Size int64  `xml:"Properties>Content-Length"`
	} `xml:"Blobs>Blob"`
	NextMarker string `xml:"NextMarker"`
}

// List returns every blob under prefix, following pagination within the entry budget.
func (a *azureBlob) List(ctx context.Context, prefix string) ([]RemoteObject, error) {
	var out []RemoteObject
	marker := ""
	for pages := 0; ; pages++ {
		q := url.Values{"restype": {"container"}, "comp": {"list"}, "maxresults": {strconv.Itoa(azurePageSize)}}
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if marker != "" {
			q.Set("marker", marker)
		}
		page, err := a.listPage(ctx, q)
		if err != nil {
			return nil, err
		}
		for _, b := range page.Blobs {
			out = append(out, RemoteObject{Key: b.Name, Size: b.Size})
		}
		if len(out) > a.set.MaxEntries || pages > a.set.MaxEntries/azurePageSize+1 {
			return nil, errors.New("backup: azure listing too large")
		}
		if marker = page.NextMarker; marker == "" {
			return out, nil
		}
	}
}

func (a *azureBlob) listPage(ctx context.Context, q url.Values) (azureListPage, error) {
	var page azureListPage
	resp, err := a.do(ctx, azureRequest{method: http.MethodGet, query: q})
	if err != nil {
		return page, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return page, azureStatusErr("list", resp)
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, a.set.MaxResponse)).Decode(&page); err != nil {
		return page, fmt.Errorf("backup: azure list: bad response: %w", err)
	}
	return page, nil
}

// Probe writes, reads back and deletes a tiny blob, timing the round trip.
func (a *azureBlob) Probe(ctx context.Context) (TestReport, error) {
	start := time.Now()
	key := ".levelrail-probe-" + strconv.FormatInt(start.UnixNano(), 36)
	remove, cleanup := probeRemover(ctx, func(ctx context.Context) error { return a.Delete(ctx, key) })
	defer cleanup()
	if err := a.Upload(ctx, key, strings.NewReader("ok")); err != nil {
		return TestReport{}, err
	}
	rc, err := a.Download(ctx, key, 0)
	if err != nil {
		return TestReport{}, err
	}
	got, readErr := io.ReadAll(io.LimitReader(rc, 64))
	_ = rc.Close()
	if readErr != nil || string(got) != "ok" {
		return TestReport{}, errors.New("backup: azure test: object read back did not match what was written")
	}
	if err := remove(); err != nil {
		return TestReport{}, err
	}
	return TestReport{OK: true, LatencyMs: time.Since(start).Milliseconds()}, nil
}
