package provision

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const linodeBaseURL = "https://api.linode.com/v4"

// linodeMaxPages bounds page-number pagination so a misbehaving server
// cannot loop a catalog request forever.
const linodeMaxPages = 20

// linodePageSize is the largest page Linode allows.
const linodePageSize = 500

// linodeImage is the Ubuntu LTS image id; it supports cloud-init metadata.
const linodeImage = "linode/ubuntu24.04"

// linodeMaxTag is Linode's tag length limit.
const linodeMaxTag = 50

// linodeIDRe keeps an empty or odd stored id from becoming a different route.
var linodeIDRe = regexp.MustCompile(`^[0-9]{1,18}$`)

// linodeLabelBad matches runs of characters Linode labels do not allow.
var linodeLabelBad = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// linodeLabelRuns matches consecutive separators, which Linode rejects.
var linodeLabelRuns = regexp.MustCompile(`[._-]{2,}`)

// Linode implements Provisioner against the Linode (Akamai) API v4
// (https://techdocs.akamai.com/linode-api), bearer token auth, no SDK.
type Linode struct {
	client *httpClient
	token  string
}

// NewLinode returns a Linode provisioner authenticating with a personal
// access token.
func NewLinode(token string) *Linode {
	// ref: 7f5020ac93c6
	return &Linode{client: newHTTPClient(linodeBaseURL, token), token: token}
}

// linodeError keeps the HTTP status but drops the provider body and any
// trace of the token.
func (l *Linode) linodeError(op string, err error) error {
	var pe *ProviderError
	if errors.As(err, &pe) {
		return fmt.Errorf("provision: linode %s: %w", op, &ProviderError{Status: pe.Status})
	}
	if l.token != "" && strings.Contains(err.Error(), l.token) {
		return fmt.Errorf("provision: linode %s: %s", op, strings.ReplaceAll(err.Error(), l.token, "[redacted]"))
	}
	return fmt.Errorf("provision: linode %s: %w", op, err)
}

type linodePage struct {
	Page  int `json:"page"`
	Pages int `json:"pages"`
}

// linodePages walks every numbered page of a list endpoint.
func linodePages[T any](ctx context.Context, l *Linode, op, path string, page func(*T) linodePage, each func(*T)) error {
	for n := 1; n <= linodeMaxPages; n++ {
		var out T
		p := fmt.Sprintf("%s?page=%d&page_size=%d", path, n, linodePageSize)
		if err := l.client.do(ctx, http.MethodGet, p, nil, &out); err != nil {
			return l.linodeError(op, err)
		}
		each(&out)
		if pg := page(&out); pg.Page >= pg.Pages {
			return nil
		}
	}
	return nil
}

type linodeRegionsResponse struct {
	Data []struct {
		ID           string   `json:"id"`
		Label        string   `json:"label"`
		Capabilities []string `json:"capabilities"`
	} `json:"data"`
	linodePage
}

// ListRegions calls GET /regions, following every page.
func (l *Linode) ListRegions(ctx context.Context) ([]Region, error) {
	var regions []Region
	err := linodePages(ctx, l, "list regions", "/regions",
		func(r *linodeRegionsResponse) linodePage { return r.linodePage },
		func(r *linodeRegionsResponse) {
			for _, x := range r.Data {
				// cloud-init user_data needs the Metadata capability.
				if !linodeHasString(x.Capabilities, "Metadata") {
					continue
				}
				regions = append(regions, Region{ID: x.ID, Name: x.Label})
			}
		})
	return regions, err
}

type linodeTypesResponse struct {
	Data []struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Memory int    `json:"memory"` // MB
		Disk   int    `json:"disk"`   // MB
		VCPUs  int    `json:"vcpus"`
		Price  struct {
			Monthly *float64 `json:"monthly"`
		} `json:"price"`
		RegionPrices []struct {
			ID      string   `json:"id"`
			Monthly *float64 `json:"monthly"`
		} `json:"region_prices"`
	} `json:"data"`
	linodePage
}

// ListSizes calls GET /linode/types. Some regions cost more than the base
// price, so a region argument picks its own price. Regions stays empty: the
// API lists only regions with different pricing, not availability.
func (l *Linode) ListSizes(ctx context.Context, region string) ([]Size, error) {
	var sizes []Size
	err := linodePages(ctx, l, "list types", "/linode/types",
		func(r *linodeTypesResponse) linodePage { return r.linodePage },
		func(r *linodeTypesResponse) {
			for _, t := range r.Data {
				monthly := t.Price.Monthly
				for _, rp := range t.RegionPrices {
					if region != "" && rp.ID == region {
						monthly = rp.Monthly
					}
				}
				// An unknown price stays empty so the price cap refuses it.
				price := ""
				if monthly != nil {
					price = strconv.FormatFloat(*monthly, 'f', 2, 64)
				}
				sizes = append(sizes, Size{
					ID: t.ID, Name: t.Label, VCPUs: t.VCPUs, Memory: t.Memory, Disk: t.Disk / 1024,
					PriceMonthly: price, Currency: "USD",
				})
			}
		})
	return sizes, err
}

// linodeTag ties an instance to its provision row. Linode tags max out at
// 50 characters, so the id is clipped to fit.
func linodeTag(provisionID string) string {
	t := "lr-prov-" + linodeLabelBad.ReplaceAllString(provisionID, "-")
	if len(t) > linodeMaxTag {
		// A short digest of the full id keeps two long ids with one prefix apart.
		sum := sha256.Sum256([]byte(provisionID))
		suffix := "-" + hex.EncodeToString(sum[:4])
		t = t[:linodeMaxTag-len(suffix)] + suffix
	}
	return t
}

// linodeLabel turns a server name into a valid, account-unique label:
// 3 to 64 chars of [A-Za-z0-9._-], no separator runs, alphanumeric ends.
func linodeLabel(name, provisionID string) string {
	clean := func(v string) string {
		v = linodeLabelBad.ReplaceAllString(v, "-")
		return linodeLabelRuns.ReplaceAllString(v, "-")
	}
	suffix := ""
	if provisionID != "" {
		suffix = "-" + clean(provisionID)
	}
	// Clip the name, not the suffix, so the unique part always survives.
	if room := 64 - len(suffix); len(suffix) < 64 && len(name) > room {
		name = name[:room]
	}
	s := strings.Trim(clean(clean(name)+suffix), "._-")
	if len(s) > 64 {
		s = strings.Trim(s[:64], "._-")
	}
	if len(s) < 3 {
		return "lr-node"
	}
	return s
}

// requireMetadata refuses a region without cloud-init metadata before any
// server is created, since the node would never enroll.
func (l *Linode) requireMetadata(ctx context.Context, region string) error {
	var out struct {
		Capabilities []string `json:"capabilities"`
	}
	if err := l.client.do(ctx, http.MethodGet, "/regions/"+url.PathEscape(region), nil, &out); err != nil {
		return l.linodeError("get region", err)
	}
	if !linodeHasString(out.Capabilities, "Metadata") {
		return fmt.Errorf("provision: linode: region %s does not support cloud-init metadata, pick another region", region)
	}
	return nil
}

// linodeRootPass is required by the API. It is random, sent once, and never
// stored or returned: access is by the cloud-init agent, not a password.
func linodeRootPass() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("provision: linode: generate root credential failed")
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type linodeCreateRequest struct {
	Region   string   `json:"region"`
	Type     string   `json:"type"`
	Image    string   `json:"image"`
	Label    string   `json:"label"`
	RootPass string   `json:"root_pass"`
	Tags     []string `json:"tags,omitempty"`
	Booted   bool     `json:"booted"`
	Metadata struct {
		UserData string `json:"user_data"`
	} `json:"metadata"`
}

type linodeInstance struct {
	ID     int      `json:"id"`
	Status string   `json:"status"`
	IPv4   []string `json:"ipv4"`
	Tags   []string `json:"tags"`
}

// publicIPv4 returns the first non-private address, or empty.
func (i linodeInstance) publicIPv4() string {
	for _, a := range i.IPv4 {
		if ip := net.ParseIP(a); ip != nil && !ip.IsPrivate() {
			return a
		}
	}
	return ""
}

// findByTag looks for an instance already tagged for this provision; rows is how many the filtered search returned.
func (l *Linode) findByTag(ctx context.Context, tag string) (match *linodeInstance, rows int, err error) {
	var out struct {
		Data []linodeInstance `json:"data"`
	}
	hdr := map[string]string{"X-Filter": `{"tags":"` + tag + `"}`}
	if _, err := l.client.doHeaders(ctx, http.MethodGet, "/linode/instances?page_size=500", hdr, nil, &out); err != nil {
		return nil, 0, l.linodeError("find instance", err)
	}
	for i := range out.Data {
		if linodeHasString(out.Data[i].Tags, tag) {
			return &out.Data[i], len(out.Data), nil
		}
	}
	return nil, len(out.Data), nil
}

// FindServerByTag returns the instance tagged for a provision row id, or "" when none exists.
// Instance tags are account wide, so region is unused.
func (l *Linode) FindServerByTag(ctx context.Context, _, provisionID string) (string, error) {
	if provisionID == "" {
		return "", errors.New("provision: linode find instance: empty provision id")
	}
	in, rows, err := l.findByTag(ctx, linodeTag(provisionID))
	if err != nil {
		return "", err
	}
	if in == nil {
		if rows > 0 {
			// The search is filtered by tag, so other rows mean the filter or the tags cannot be trusted.
			return "", errors.New("provision: linode find instance: the tag search returned instances without the tag")
		}
		return "", nil
	}
	return strconv.Itoa(in.ID), nil
}

// CreateServer calls POST /linode/instances. Linode has no idempotency key,
// so a retry first finds an instance tagged with the same ProvisionID and
// returns it instead of creating a second server.
// AllowSSHInbound is ignored: an account may have a default Cloud Firewall; this driver attaches none.
func (l *Linode) CreateServer(ctx context.Context, opts CreateOpts) (serverID, ipAddr string, err error) {
	if opts.ProvisionID != "" {
		existing, _, err := l.findByTag(ctx, linodeTag(opts.ProvisionID))
		if err != nil {
			return "", "", err
		}
		if existing != nil {
			return strconv.Itoa(existing.ID), existing.publicIPv4(), nil
		}
	}
	if err := l.requireMetadata(ctx, opts.Region); err != nil {
		return "", "", err
	}
	pass, err := linodeRootPass()
	if err != nil {
		return "", "", err
	}
	req := linodeCreateRequest{
		Region: opts.Region, Type: opts.Size, Image: linodeImage,
		Label: linodeLabel(opts.Name, opts.ProvisionID), RootPass: pass, Booted: true,
		Tags: []string{"levelrail"},
	}
	if opts.ProvisionID != "" {
		req.Tags = append(req.Tags, linodeTag(opts.ProvisionID))
	}
	req.Metadata.UserData = base64.StdEncoding.EncodeToString([]byte(opts.UserData))
	var out linodeInstance
	if err := l.client.do(ctx, http.MethodPost, "/linode/instances", req, &out); err != nil {
		return "", "", l.linodeError("create instance", err)
	}
	return strconv.Itoa(out.ID), out.publicIPv4(), nil
}

// GetServer calls GET /linode/instances/{id}.
func (l *Linode) GetServer(ctx context.Context, id string) (ServerStatus, string, error) {
	if !linodeIDRe.MatchString(id) {
		return "", "", errors.New("provision: linode get instance: invalid instance id")
	}
	var out linodeInstance
	if err := l.client.do(ctx, http.MethodGet, "/linode/instances/"+id, nil, &out); err != nil {
		return "", "", l.linodeError("get instance", err)
	}
	ip := out.publicIPv4()
	return linodeStatus(out.Status, ip), ip, nil
}

func linodeStatus(status, ip string) ServerStatus {
	switch status {
	case "running":
		if ip != "" {
			return ServerStatusRunning
		}
		return ServerStatusPending
	case "provisioning", "booting", "rebooting", "migrating", "cloning", "restoring", "rebuilding", "busy":
		return ServerStatusPending
	default:
		return ServerStatusError
	}
}

// DeleteServer calls DELETE /linode/instances/{id} for the stored id only. A
// 404 means it is already gone, which is success for a retried destroy.
func (l *Linode) DeleteServer(ctx context.Context, id string) error {
	if !linodeIDRe.MatchString(id) {
		return errors.New("provision: linode delete instance: invalid instance id")
	}
	err := l.client.do(ctx, http.MethodDelete, "/linode/instances/"+id, nil, nil)
	var pe *ProviderError
	if errors.As(err, &pe) && pe.Status == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return l.linodeError("delete instance", err)
	}
	return nil
}

// linodeHasString reports a case-insensitive match, since Linode may
// normalize tag case.
func linodeHasString(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}
