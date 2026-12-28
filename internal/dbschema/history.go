package dbschema

import (
	"slices"
	"time"
)

// DroppedData names the tables and columns a set of changes removed.
func DroppedData(changes []Change) []string {
	// ref: 9c2b42034122
	var out []string
	for _, c := range changes {
		if c.Kind != ChangeRemoved {
			continue
		}
		switch c.Object {
		case ObjectTable:
			out = append(out, "table "+c.Schema+"."+c.Name)
		case ObjectColumn:
			out = append(out, "column "+c.Schema+"."+c.Table+"."+c.Name)
		}
	}
	return out
}

// DeploysSince names the apps whose latest deploy activity is after since.
func DeploysSince(apps []string, activity map[string]time.Time, since time.Time) []string {
	out := []string{}
	for _, a := range apps {
		if at, ok := activity[a]; ok && at.After(since) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out
}

// SnapshotDue reports whether a database should be read again: never read, a linked
// app deployed since, or the interval passed.
func SnapshotDue(checked, now time.Time, interval time.Duration, deployed []string) bool {
	return checked.IsZero() || len(deployed) > 0 || now.Sub(checked) >= interval
}
