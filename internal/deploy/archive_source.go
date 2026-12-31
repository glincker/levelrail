package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

var (
	archiveRepoPattern   = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*/[\w.-]+$`)
	archiveSHA256Pattern = lazyre.New(`^[0-9a-f]{64}$`)
)

// ValidateArchiveSource checks and normalizes a source before it is stored.
func ValidateArchiveSource(s *store.AppArchiveSource) error {
	// ref: 32d9614add45
	s.URL, s.Repo, s.Asset = strings.TrimSpace(s.URL), strings.TrimSpace(s.Repo), strings.TrimSpace(s.Asset)
	s.SHA256 = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s.SHA256)), "sha256:")
	switch s.BuildType {
	case "static", "dockerfile", "railpack":
	default:
		return errors.New("build_type must be static, dockerfile or railpack")
	}
	switch s.Kind {
	case store.ArchiveSourceURL:
		if !strings.HasPrefix(s.URL, "https://") {
			return errors.New("url must be an https URL")
		}
		if !archiveSHA256Pattern.MatchString(s.SHA256) {
			return errors.New("sha256 of the archive is required")
		}
		s.Repo, s.Asset = "", ""
	case store.ArchiveSourceRelease:
		if !archiveRepoPattern.MatchString(s.Repo) {
			return errors.New("repo must look like owner/name")
		}
		if _, err := path.Match(s.Asset, ""); err != nil || s.Asset == "" {
			return errors.New("asset must be a file name or pattern such as app-*.tar.gz")
		}
		s.URL, s.SHA256 = "", ""
	default:
		return errors.New("kind must be url or release")
	}
	return nil
}

// ReleaseAsset is the file of a release to deploy and how to verify it.
type ReleaseAsset struct {
	Version, URL string
	// SHA256 is the forge's recorded digest; ChecksumURL is the sidecar used when it has none.
	SHA256, ChecksumURL string
	// APIURL and ChecksumAPIURL download the same files with a token, for private repositories.
	APIURL, ChecksumAPIURL string
}

// PickReleaseAsset reads a GitHub "latest release" document.
func PickReleaseAsset(body []byte, pattern string) (ReleaseAsset, error) {
	var rel struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			API    string `json:"url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return ReleaseAsset{}, fmt.Errorf("read release: %w", err)
	}
	for _, a := range rel.Assets {
		if ok, _ := path.Match(pattern, a.Name); !ok || strings.HasSuffix(a.Name, ".sha256") {
			continue
		}
		out := ReleaseAsset{Version: rel.Tag, URL: a.URL, APIURL: a.API}
		if sum, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && archiveSHA256Pattern.MatchString(sum) {
			out.SHA256 = sum
			return out, nil
		}
		for _, side := range rel.Assets {
			if side.Name == a.Name+".sha256" {
				out.ChecksumURL, out.ChecksumAPIURL = side.URL, side.API
				return out, nil
			}
		}
		return ReleaseAsset{}, fmt.Errorf("release %s publishes no checksum for %s", rel.Tag, a.Name)
	}
	return ReleaseAsset{}, fmt.Errorf("release %s has no asset matching %q", rel.Tag, pattern)
}

// ParseChecksumFile reads the digest from a "<sha256>  <name>" sidecar.
func ParseChecksumFile(body []byte) (string, error) {
	fields := strings.Fields(string(body))
	if len(fields) == 0 || !archiveSHA256Pattern.MatchString(strings.ToLower(fields[0])) {
		return "", errors.New("checksum file holds no sha256")
	}
	return strings.ToLower(fields[0]), nil
}
