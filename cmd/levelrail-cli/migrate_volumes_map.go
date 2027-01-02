package main

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/spec"
)

// mappedVolume is a named volume carried into app.yaml and the create body.
type mappedVolume struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type sourceVolume struct {
	Name          string
	HostPath      string
	ContainerPath string
	ReadOnly      bool
}

// mapSourceVolumes imports named volumes and reports every mount it cannot carry, so none is lost silently.
func mapSourceVolumes(vols []sourceVolume, buildType string, issues []migrationIssue) ([]mappedVolume, []migrationIssue) {
	// ref: 0213030f8888
	var out []mappedVolume
	names, paths := map[string]bool{}, map[string]bool{}
	for _, v := range vols {
		src := v.Name
		if v.HostPath != "" {
			src = v.HostPath
		}
		label := fmt.Sprintf("%s -> %s", src, v.ContainerPath)
		target := path.Clean(v.ContainerPath)
		switch {
		case buildType == spec.BuildStatic:
			issues = appendIssue(issues, "volumes", issueDropped, "volume "+label+" was not imported: a static site has no running container")
		case v.HostPath != "":
			issues = appendIssue(issues, "volumes", issueDropped, fmt.Sprintf(
				"bind mount %s was not imported: the API cannot create host folder mounts. Copy the data, then deploy this app from a compose file with \"- %s:%s\"", label, v.HostPath, v.ContainerPath))
		case !path.IsAbs(v.ContainerPath) || len(target) < 2:
			issues = appendIssue(issues, "volumes", issueDropped, "volume "+label+" was not imported: the mount path must be an absolute path inside the container, attach storage by hand")
		case paths[target]:
			issues = appendIssue(issues, "volumes", issueDropped, "volume "+label+" was not imported: another volume is already mounted at that path")
		default:
			base := platformimport.SanitizeName(v.Name)
			if v.Name == "" {
				base = platformimport.SanitizeName("data" + strings.ReplaceAll(target, "/", "-"))
			}
			name := base
			for i := 2; names[name]; i++ {
				name = base + "-" + strconv.Itoa(i)
			}
			names[name], paths[target] = true, true
			out = append(out, mappedVolume{Name: name, Path: target})
			detail := fmt.Sprintf("volume %s is imported as %s at %s and is created empty: copy the data before you switch traffic", src, name, target)
			if v.ReadOnly {
				detail += ". The read-only flag is not kept"
			}
			issues = appendIssue(issues, "volumes", issueReview, detail)
		}
	}
	return out, issues
}
