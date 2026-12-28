// Package platformimport reads apps from another self-hosted platform
// (read-only) into a neutral model and maps it to this platform's
// resources. The source credential is used in memory only.
package platformimport

import "context"

// Platform identifies a supported source.
type Platform string

// Supported source platforms.
const (
	Coolify  Platform = "coolify"
	Dokploy  Platform = "dokploy"
	CapRover Platform = "caprover"
	Heroku   Platform = "heroku"
	Vercel   Platform = "vercel"
	Render   Platform = "render"
	// Portainer is read through its stacks API.
	Portainer Platform = "portainer"
	// DigitalOcean lists App Platform apps through the public API.
	DigitalOcean Platform = "digitalocean"
	// ECS reads pasted AWS task definitions, no AWS API.
	ECS Platform = "ecs"
	// Railway reads projects through the GraphQL API.
	Railway Platform = "railway"
	// Fly reads an organization through the Machines API.
	Fly Platform = "fly"
	// Easypanel reads a pasted export or a docker inspect snapshot.
	Easypanel Platform = "easypanel"
	// Netlify lists sites through the public API.
	Netlify Platform = "netlify"
	// Nomad reads pasted job JSON.
	Nomad   Platform = "nomad"
	Compose Platform = "compose"
	Dokku   Platform = "dokku"
	// Docker is a docker inspect snapshot of one host, no platform API.
	Docker Platform = "docker"
	// DockerSSH reads one host's Docker socket through an SSH login, no platform API.
	DockerSSH Platform = "docker-ssh"
	// DokkuSSH runs read-only dokku subcommands on a host through the same SSH login.
	DokkuSSH Platform = "dokku-ssh"
)

// Source discovers the neutral model from one source platform.
type Source interface {
	Discover(ctx context.Context) (*Discovery, error)
}

// SourceKind says where an app's code comes from.
type SourceKind string

// Where an app comes from.
const (
	SourceImage   SourceKind = "image"
	SourceGit     SourceKind = "git"
	SourceUnknown SourceKind = "unknown"
)

// Env is one environment variable. Secret is true when the source marked
// it secret or the key looks like one.
type Env struct {
	Key    string
	Value  string
	Secret bool
	// BuildTime marks a variable the source only exposes during the image build.
	BuildTime bool
}

// Volume is a persistent mount.
type Volume struct {
	Name          string
	HostPath      string
	ContainerPath string
	ReadOnly      bool
	// SizeBytes is 0 when the source API does not report volume sizes.
	SizeBytes int64
}

// HealthCheck is an HTTP probe, or an exec probe when Exec is set.
type HealthCheck struct {
	Path            string
	Exec            []string
	IntervalSeconds int
	TimeoutSeconds  int
	Retries         int
}

// Cron is a scheduled command.
type Cron struct {
	Name     string
	Schedule string
	Command  string
}

// Process is one extra process of an app. Command is empty when the source does not report it.
type Process struct {
	Name     string `json:"name"`
	Command  string `json:"command,omitempty"`
	Replicas int    `json:"replicas"`
}

// App is one application in the neutral model.
type App struct {
	SourceID    string
	Name        string
	Project     string
	Environment string
	// Server names the source host the app runs on, empty when unreported.
	Server string
	// BuildPack is the source's own build method name, unmapped.
	BuildPack string
	// PrivateRepo is true when the source needs credentials to clone.
	PrivateRepo bool
	Kind        SourceKind
	Image       string
	// ImageID is the source host's local image ID, set by snapshot sources.
	ImageID string
	// SourceContainer is the running container's ID on the source host, set by live Docker sources.
	SourceContainer string
	// HostBuilt marks an image built on the source host and absent from any registry.
	HostBuilt   bool
	GitURL      string
	GitBranch   string
	BuildMethod string
	BuildPath   string
	Port        int
	Env         []Env
	Domains     []string
	Volumes     []Volume
	Replicas    int
	Health      *HealthCheck
	Crons       []Cron
	// Processes are the workers and release command that run from the app's own image.
	Processes   []Process
	MemoryBytes int64
	NanoCPUs    int64
	// Policy carries the source's proxy flags. Never a credential or hash.
	Policy DomainPolicy
	// Build is how the source builds and deploys the app, validated and secret free.
	Build BuildSettings
	// Files are config file mounts copied byte for byte from the source.
	Files []AppFile
	// Ingress is basic auth, redirects and header rules translated from the source proxy settings.
	Ingress *IngressPlan
	// Previews is true when the source ran preview deployments for the app.
	Previews bool
	// NetworkPeers names the other resources that shared a custom network with the app.
	NetworkPeers []string
	Notes        []Note
}

// BuildSettings carries the source's build and deploy settings so a staged app builds the same way.
// Paths are repository relative; a command that holds a secret-looking value is never kept here.
type BuildSettings struct {
	BaseDirectory  string
	DockerfilePath string
	InstallCommand string
	BuildCommand   string
	StartCommand   string
	PublishDir     string
	PreDeploy      string
	PostDeploy     string
	// BuildTimeKeys names the variables the source only exposes during the build.
	BuildTimeKeys []string
}

// BackupSchedule is one scheduled database backup on the source.
type BackupSchedule struct {
	Schedule string
	Enabled  bool
	// Remote is true when the source also uploads the backup to S3.
	Remote bool
	// SourceID, DestinationID and KeepLatest are set by sources that bind a schedule to a destination.
	SourceID      string
	DestinationID string
	KeepLatest    int
}

// Server is a host the source platform deploys to.
type Server struct {
	Name    string
	Address string
	// Proxy names the reverse proxy the source runs there, empty when none.
	Proxy string
	// BuildServer is true when the source uses the host only to build images.
	BuildServer bool
	Reachable   bool
}

// Database is a managed database in the source platform.
type Database struct {
	SourceID string
	Name     string
	Project  string
	Engine   string
	Version  string
	// Environment and InternalHost are set by sources that give each
	// database an in-network hostname apps connect to.
	Environment  string
	InternalHost string
	// Server, User, DBName, Public and PublicPort describe how the source
	// exposes the database. No credential is ever read here.
	Server     string
	User       string
	DBName     string
	Public     bool
	PublicPort int
	Backups    []BackupSchedule
}

// SecretMask replaces a secret value stored in a Service.
const SecretMask = "********"

// Service is a one-click service stack read from the source. Compose is the
// stack's compose body with inline secret values masked; Env values of secret
// keys are masked too. Both are empty when the source read failed softly.
type Service struct {
	SourceID    string
	Name        string
	Project     string
	Environment string
	Server      string
	Type        string
	Compose     string
	Env         []Env
}

// Note is a per-item caveat found while reading the source.
type Note struct {
	// Area groups notes in the exit report, such as "webhook" or "command". Empty means general.
	Area   string
	Reason string
	Manual string
}

// Unsupported is something that cannot be imported.
type Unsupported struct {
	Kind     string
	SourceID string
	Name     string
	Reason   string
	Manual   string
	// Context the source reported about the unsupported item, for display.
	Project     string
	Environment string
	Server      string
	Source      string
	Domains     []string
	Port        int
}

// Discovery is everything read from a source.
type Discovery struct {
	Platform Platform
	Projects []string
	// Environments lists every source environment, including empty ones.
	Environments []SourceEnvironment
	Apps         []App
	Databases    []Database
	Unsupported  []Unsupported
	// Services holds each one-click service's masked compose body and env.
	Services []Service
	// ComposeApps are multi-service stacks imported as compose apps.
	ComposeApps []ComposeApp
	Servers     []Server
	// Destinations are object-storage backup targets, read without their keys.
	Destinations []BackupDestination
	// Notifications are alert providers, read without their tokens or webhook URLs.
	Notifications []NotificationProvider
	// Warnings are source reads that failed softly, so the plan lacks that detail.
	Warnings []string
}

// SourceEnvironment is one environment of a source project.
type SourceEnvironment struct {
	Project string
	Name    string
}

// DomainPolicy is the neutral form of per-app proxy flags. Basic auth keeps
// only the user name: the source hash is never read into the model.
type DomainPolicy struct {
	ForceHTTPS    bool
	WebSocket     bool
	RedirectTo    string
	BasicAuthUser string
}

// Empty reports whether the source set no proxy flag.
func (p DomainPolicy) Empty() bool {
	return !p.ForceHTTPS && !p.WebSocket && p.RedirectTo == "" && p.BasicAuthUser == ""
}
