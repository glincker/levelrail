package application

import (
	"errors"
	"fmt"
	"maps"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// errSecretFilesRemote refuses file delivery on a node the control plane cannot mount on.
var errSecretFilesRemote = errors.New("secret files are only supported on the control plane's own node")

// secretFileEnvSuffix names the variable that points an app at its secret file.
const secretFileEnvSuffix = "_FILE"

// applySecretFiles moves the variables marked for file delivery out of spec.Env
// into spec.SecretFiles. It leaves the caller's env map untouched, and every
// failure fails the create: the value never falls back to the environment.
func (c *Controller) applySecretFiles(desired *store.DesiredService, spec *docker.ContainerSpec) error {
	// ref: 32b623ba2229
	if len(desired.SecretFileEnv) == 0 {
		return nil
	}
	env := maps.Clone(spec.Env)
	var files []docker.SecretFile
	for _, key := range desired.SecretFileEnv {
		value, ok := env[key]
		if !ok {
			continue
		}
		if !docker.ValidSecretFileName(key) {
			return fmt.Errorf("secret file delivery: %q cannot be a file name", key)
		}
		target := docker.SecretFilePath(key)
		for _, f := range spec.Files {
			if f.Path == target {
				return fmt.Errorf("secret file delivery: an app file already uses %s", target)
			}
		}
		delete(env, key)
		files = append(files, docker.SecretFile{Name: key, Value: []byte(value)})
		if _, set := env[key+secretFileEnvSuffix]; !set {
			env[key+secretFileEnvSuffix] = target
		}
	}
	if len(files) == 0 {
		return nil
	}
	local := ""
	if c.meshDB != nil {
		local = c.meshDB.LocalNodeID
	}
	if !SameNode(desired.NodeID, "", local) {
		return errSecretFilesRemote
	}
	spec.Env, spec.SecretFiles = env, files
	return nil
}
