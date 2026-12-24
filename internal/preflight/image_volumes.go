package preflight

import (
	"context"
	"path"
)

// imageVolumeCheckPrefix is followed by the path, which the dashboard reads to fill the form.
const imageVolumeCheckPrefix = "image_volume:"

// checkImageVolumes warns about VOLUME paths with nothing attached: Docker
// gives each new container an empty anonymous volume, so data does not carry over.
func checkImageVolumes(ctx context.Context, req Request, env Env) []Check {
	if req.Image == "" || env.ImageVolumes == nil {
		return nil
	}
	declared, err := env.ImageVolumes(ctx, req.Image)
	if err != nil {
		return nil
	}
	mounted := make(map[string]bool, len(req.VolumePaths))
	for _, p := range req.VolumePaths {
		mounted[path.Clean(p)] = true
	}
	var out []Check
	for _, p := range declared {
		p = path.Clean(p)
		if mounted[p] {
			continue
		}
		out = append(out, warn(imageVolumeCheckPrefix+p, "Storage for "+p,
			"the image keeps data in "+p+" and no volume is attached, so it is lost on the next deploy",
			"Add a volume at "+p+" (form: Storage, CLI: --volume "+p+")."))
	}
	return out
}
