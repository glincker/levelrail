package deploy

import (
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/envsensitive"
	"github.com/glincker/levelrail/internal/spec"
)

// emitBrowserSecretWarnings warns, before the build, about variables stored as
// secret whose name a framework puts in browser code. It names the variable,
// never the value.
func emitBrowserSecretWarnings(progress func(build.ProgressEvent), env map[string]spec.EnvVar) {
	// ref: 542fa2c2eebf
	if progress == nil {
		return
	}
	var secret []string
	for name, v := range env {
		if v.Secret || v.SecretRef != nil || v.Vault != nil {
			secret = append(secret, name)
		}
	}
	for _, name := range envsensitive.BrowserExposed(secret) {
		progress(build.ProgressEvent{Step: stepBuildEnv, Stream: "stderr", Log: "warning: " + name +
			" is stored as a secret, but its prefix means the framework puts it in browser code. Secrets are not passed to the build, so it will be empty in the browser. If it must stay private, rename it without the prefix. If it is public, store it as a plain value."})
	}
}
