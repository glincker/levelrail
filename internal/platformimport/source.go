package platformimport

import "fmt"

// NewSource builds a live source adapter for a platform. The token is the
// Coolify bearer token, Dokploy API key, CapRover password Heroku API token, Vercel token, Render, Portainer or DigitalOcean API key.
func NewSource(platform Platform, baseURL, token string, o ClientOptions) (Source, error) {
	if token == "" {
		return nil, fmt.Errorf("a token is required")
	}
	if o.Team != "" && platform != Vercel && platform != Fly {
		return nil, fmt.Errorf("team_id is only supported for the vercel and fly platforms")
	}
	switch platform {
	case Coolify:
		return NewCoolify(baseURL, token, o)
	case Dokploy:
		return NewDokploy(baseURL, token, o)
	case CapRover:
		return NewCapRover(baseURL, token, o)
	case Heroku:
		return NewHeroku(baseURL, token, o)
	case Vercel:
		return NewVercel(baseURL, token, o)
	case Render:
		return NewRender(baseURL, token, o)
	case Portainer:
		return NewPortainer(baseURL, token, o)
	case Netlify:
		return NewNetlify(baseURL, token, o)
	case Fly:
		return NewFly(baseURL, token, o)
	case Railway:
		return NewRailway(baseURL, token, o)
	case DigitalOcean:
		return NewDOApps(baseURL, token, o)
	default:
		return nil, fmt.Errorf("unsupported platform %q", platform)
	}
}

// NewFileSource builds a source from pasted export content, false when the
// platform is not one of these file based ones.
func NewFileSource(platform Platform, data []byte) (Source, bool) {
	switch platform {
	case Nomad:
		return NomadSource{Data: data}, true
	case Easypanel:
		return EasypanelSource{Data: data}, true
	case ECS:
		return ECSSource{Data: data}, true
	default:
		return nil, false
	}
}

// ParsePlatform validates a platform name: a live source or a pasted file.
func ParsePlatform(s string) (Platform, error) {
	switch Platform(s) {
	case Coolify, Dokploy, CapRover, Heroku, Vercel, Render, Portainer, DigitalOcean, ECS, Railway, Fly, Easypanel, Netlify, Nomad, Docker, DockerSSH, DokkuSSH, Compose, Dokku:
		return Platform(s), nil
	default:
		return "", fmt.Errorf("platform must be coolify, dokploy, caprover, heroku, vercel, render, portainer, digitalocean, railway, fly, netlify, ecs, nomad, easypanel, docker, docker-ssh, dokku-ssh, compose or dokku")
	}
}
