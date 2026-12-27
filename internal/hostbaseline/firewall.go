package hostbaseline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

var firewallRuleFiles = []string{
	"etc/nftables.conf",
	"etc/ufw/user.rules",
	"etc/ufw/user6.rules",
	"etc/iptables/rules.v4",
	"etc/iptables/rules.v6",
}

// Packet and byte counters that iptables-save writes; they change without any rule changing.
var iptablesCounters = regexp.MustCompile(`\[\d+:\d+\]`)

// collectFirewall hashes the saved rule files under root. It never runs a firewall tool, so
// rules loaded by hand and not saved are not seen.
func collectFirewall(root string) store.NodeBaselineSection {
	// ref: 4b16956ed8e1
	out := configFiles{Files: map[string]string{}}
	for _, name := range firewallRuleFiles {
		raw, err := os.ReadFile(filepath.Join(root, name)) // #nosec G304 -- fixed names under the given root
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return store.NodeBaselineSection{}
		}
		if strings.HasPrefix(name, "etc/iptables/") {
			raw = []byte(stableIptables(string(raw)))
		}
		sum := sha256.Sum256(raw)
		out.Files[name] = hex.EncodeToString(sum[:])
	}
	data, err := json.Marshal(out)
	if err != nil {
		return store.NodeBaselineSection{}
	}
	return store.NodeBaselineSection{Known: true, Data: data}
}

// stableIptables drops the dated comments and counters that differ between two saves of the same rules.
func stableIptables(s string) string {
	var kept []string
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		kept = append(kept, strings.TrimSpace(iptablesCounters.ReplaceAllString(line, "")))
	}
	return strings.Join(kept, "\n")
}
