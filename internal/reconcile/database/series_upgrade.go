package database

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/glincker/levelrail/internal/store"
)

// Series is a MySQL or MariaDB release series such as 8.4 or 10.11. MySQL calls these
// "8.0" and "8.4", so the leading number alone never names a major version here.
type Series struct {
	Major, Minor int
	// HasMinor is false for a floating tag such as "8", whose series only the running server knows.
	HasMinor bool
}

func (s Series) String() string {
	// ref: b4d14c0a8811
	if !s.HasMinor {
		return strconv.Itoa(s.Major)
	}
	return fmt.Sprintf("%d.%d", s.Major, s.Minor)
}

func (s Series) before(o Series) bool {
	return s.Major < o.Major || (s.Major == o.Major && s.Minor < o.Minor)
}

var (
	seriesPattern     = regexp.MustCompile(`^(\d+)(?:\.(\d+))?(?:\.\d+)*(?:-.*)?$`)
	prereleasePattern = regexp.MustCompile(`(?i)(alpha|beta|rc|dmr|preview)`)
)

// ParseSeries reads the series of an image tag or of a server's own VERSION() string.
func ParseSeries(version string) (Series, bool) {
	m := seriesPattern.FindStringSubmatch(version)
	if m == nil {
		return Series{}, false
	}
	major, err := strconv.Atoi(m[1])
	if err != nil {
		return Series{}, false
	}
	if m[2] == "" {
		return Series{Major: major}, true
	}
	minor, err := strconv.Atoi(m[2])
	return Series{Major: major, Minor: minor, HasMinor: true}, err == nil
}

// IsMySQLFamily reports whether engine is MySQL or MariaDB.
func IsMySQLFamily(engine string) bool { return isMySQLFamily(engine) }

// CheckSeriesUpgrade decides whether a dump and restore from one MySQL or MariaDB series to
// another follows a path the vendor supports. A floating from tag is only partly checked:
// call again with the running server's version before touching data.
func CheckSeriesUpgrade(engine, from, to string) error {
	f, fromOK := ParseSeries(from)
	t, toOK := ParseSeries(to)
	if !fromOK || !toOK {
		return fmt.Errorf("cannot compare %q with %q: use numeric versions", from, to)
	}
	if !t.HasMinor {
		return fmt.Errorf("version %q does not name a release series: use one such as %q", to, map[string]string{store.EngineMySQL: "8.4", store.EngineMariaDB: "11.4"}[engine])
	}
	if prereleasePattern.MatchString(to) {
		return fmt.Errorf("version %q is a prerelease: a major upgrade needs a stable release", to)
	}
	if t.Major < f.Major || (f.HasMinor && t.before(f)) {
		return errors.New("downgrading to an older release series is not supported; roll back an earlier upgrade instead")
	}
	if f.HasMinor && f == t {
		return errors.New("the release series is unchanged: use PUT /version for a patch change")
	}
	switch engine {
	case store.EngineMySQL:
		return checkMySQLPath(f, t)
	case store.EngineMariaDB:
		if f.Major < 10 {
			return fmt.Errorf("upgrading from MariaDB %s is not supported here: restore a backup into a new database", f)
		}
		return nil
	}
	return fmt.Errorf("%s has no release series upgrade", engine)
}

// CheckSameSeries refuses an image swap that moves a MySQL or MariaDB data directory to another
// series: there is no way back in place, and going down can corrupt it. Floating tags pass.
func CheckSameSeries(engine, from, to string) error {
	f, fromOK := ParseSeries(from)
	t, toOK := ParseSeries(to)
	if !isMySQLFamily(engine) || !fromOK || !toOK || !f.HasMinor || !t.HasMinor || f == t {
		return nil
	}
	return fmt.Errorf("changing %s major version %s to %s in place cannot be undone and would risk the data directory: %s", engine, f, t, majorChangeAdvice(engine))
}

// checkMySQLPath follows the MySQL manual's upgrade paths: one LTS to the next, or to an
// innovation release before the one after it. Series newer than the ones known here are refused.
func checkMySQLPath(f, t Series) error {
	if f.Major < 8 {
		return fmt.Errorf("upgrading from MySQL %s is not supported here: its logins and SQL modes differ too much, restore a backup into a new database", f)
	}
	if t.Major > 9 || (t.Major == 8 && t.Minor > 4) {
		return fmt.Errorf("MySQL %s is not a release series with a known upgrade path", t)
	}
	if t.Major == 9 && f.Major == 8 && f.HasMinor && f.Minor < 4 {
		return fmt.Errorf("MySQL does not support skipping 8.4: upgrade from %s to 8.4 first, then to %s", f, t)
	}
	return nil
}
