import {
  Suspense,
  createElement,
  lazy,
  type ComponentType,
  type SVGProps,
} from 'react'
import { DARK_MARK_CLASS, WHITE_MARKS } from './brandDarkMarks'

// Brand/service marks sourced from @thesvg/react, each its own lazy chunk so
// a page only downloads the marks it renders. Distinct from the UI icons in @thesvg/ui-react
// (ADR 014): brand marks identify a third-party technology, UI chrome icons
// don't.
// The names live here (sync, tiny); the dynamic-import map is a separate
// chunk so the shell does not carry ~200 import() thunks on first load.
const BRAND_ICON_NAME_LIST = [
  'docker',
  'coolify',
  'dokploy',
  'caprover',
  'dokku',
  'heroku',
  'portainer',
  'postgres',
  'redis',
  'mysql',
  'mongodb',
  'sqlite',
  'mariadb',
  'keydb',
  'dragonfly',
  'valkey',
  'timescaledb',
  'clickhouse',
  'meilisearch',
  'qdrant',
  'typesense',
  'memcached',
  'nats',
  'rabbitmq',
  'dynamodb',
  'neon',
  'supabase',
  'aws-rds',
  'aws-aurora',
  'planetscale',
  'upstash',
  'node',
  'go',
  'java',
  'nextjs',
  'vite',
  'svelte',
  'nuxt',
  'astro',
  'hugo',
  'jekyll',
  'eleventy',
  'nestjs',
  'flask',
  'rust',
  'django',
  'fastapi',
  'laravel',
  'spring',
  'ruby',
  'python',
  'dotnet',
  'prisma',
  'drizzle',
  'sqlalchemy',
  'discord',
  'slack',
  'telegram',
  'pagerduty',
  'microsoft-teams',
  'github',
  'gravatar',
  'github-actions',
  'circleci',
  'jenkins',
  'buildkite',
  'gitlab',
  'bitbucket',
  'mattermost',
  'ntfy',
  'resend',
  'rocketchat',
  'opsgenie',
  'webex',
  'google-chat',
  'google',
  'microsoft',
  'gitea',
  'forgejo',
  'openid',
  'facebook',
  'linkedin',
  'twitch',
  'linear',
  'vercel',
  'huggingface',
  'figma',
  'salesforce',
  'codeberg',
  'cognito',
  'dropbox',
  'kakao',
  'patreon',
  'okta',
  'keycloak',
  'auth0',
  'authentik',
  'cloudflare',
  'aws',
  'digitalocean',
  'fly-io',
  'railway',
  'nomad',
  'easypanel',
  'hetzner',
  'hostinger',
  'linode',
  'akamai',
  'azure',
  'google-cloud',
  'oracle',
  'oracle-badge',
  'alibaba',
  'alibaba-cloud',
  'tencent',
  'backblaze',
  'minio',
  'harbor',
  'jfrog',
  'route53',
  's3',
  'ecr',
  'google-artifact-registry',
  'gandi',
  'godaddy',
  'namecheap',
  'letsencrypt',
  'porkbun',
  'netlify',
  'spaceship',
  'ngrok',
  'mailgun',
  'wasabi',
  'scaleway',
  'ovhcloud',
  'vultr',
  'google-cloud-storage',
  'google-drive',
  'onedrive',
  'opnsense',
  'mikrotik',
  'openwrt',
  'quay',
  'azure-container-registry',
  'npm',
  'pypi',
  'maven',
  'nuget',
  'cargo',
  'rubygems',
  'newrelic',
  'datadog',
  'sonatype',
  'pushover',
  'lark',
  'gotify',
  'matrix-org',
  'matrix',
  'twilio',
  'alibabacloud',
  'zulip',
  'doppler',
  'infisical',
  'vault',
  'onepassword',
  'google-authenticator',
  'authy',
  'proton-authenticator',
  'azure-devops',
  'axiom',
  'opensearch',
  'betterstack',
  'grafana',
  'opentelemetry',
  'chrome',
  'firefox',
  'safari',
  'edge',
  'opera',
  'brave',
  'apple',
  'windows',
  'linux',
  'android',
  'curl',
  'openai',
  'claude-code',
  'cursor',
  'codex',
  'vscode',
  'windsurf',
  'anthropic',
  'google-gemini',
  'mistral',
  'groq',
  'together-ai',
  'openrouter',
  'deepseek',
  'xai',
  'fireworks',
  'nginx',
  'traefik',
  'caddy',
  'ollama',
  'perplexity',
  'vllm',
  'lm-studio',
  'kubernetes',
  'amazon-eks',
  'azure-aks',
  'glinr',
  'tailscale',
  'wireguard',
  'debian',
  'raspberry-pi',
  'k3s',
  'proxmox',
  'synology',
  'truenas',
  'unraid',
  'qnap',
  'instabox',
] as const

export type BrandIconName = (typeof BRAND_ICON_NAME_LIST)[number]

// Enumerates the available marks (a picker grid) without listing them twice.
// eslint-disable-next-line react-refresh/only-export-components
export const BRAND_ICON_NAMES: BrandIconName[] = [...BRAND_ICON_NAME_LIST]

type LogoComponent = ComponentType<SVGProps<SVGSVGElement>>
type VariantLogo = ComponentType<SVGProps<SVGSVGElement> & { variant?: string }>

// Default variants that don't work on a light tile (white-only or wordmark lockups).
const DEFAULT_VARIANT: Partial<Record<BrandIconName, string>> = {
  // Default apple is a white fill, invisible on a light tile; light follows currentColor.
  apple: 'light',
  mysql: 'light',
  go: 'mono',
  cargo: 'light',
  mattermost: 'light',
  openrouter: 'light',
  // White fill by default; the mono mark follows the theme's text colour.
  godaddy: 'mono',
  onepassword: 'mono',
  vercel: 'mono',
  patreon: 'mono',
}

// Brands with a single-colour variant that follows currentColor.
const MONO_NAMES: ReadonlySet<BrandIconName> = new Set<BrandIconName>([
  'django',
  'prisma',
  'drizzle',
  'github',
  'circleci',
  'google',
  'gitea',
  'go',
  'cloudflare',
  'docker',
  'aws',
  'digitalocean',
  'hetzner',
  'akamai',
  'google-cloud',
  'backblaze',
  'minio',
  'harbor',
  'jfrog',
  'cursor',
  'codex',
  'windsurf',
  'glinr',
  'synology',
])

const NAME_SET: ReadonlySet<string> = new Set<string>(BRAND_ICON_NAMES)

// eslint-disable-next-line react-refresh/only-export-components
export function isBrandIconName(name: string): name is BrandIconName {
  return NAME_SET.has(name)
}

// eslint-disable-next-line react-refresh/only-export-components
export function hasMonoVariant(name: BrandIconName): boolean {
  return MONO_NAMES.has(name)
}

function lazyLogo(name: BrandIconName, variant: string | undefined) {
  return lazy(async () => {
    const { BRAND_ICON_LOADERS } = await import('./brandIconLoaders')
    const Logo = (await BRAND_ICON_LOADERS[name]()).default as VariantLogo
    const Variant: LogoComponent = (props) =>
      createElement(Logo, variant ? { ...props, variant } : props)
    return { default: Variant }
  })
}

const DEFAULT_LOGOS = {} as Record<BrandIconName, LogoComponent>
const MONO_LOGOS: Partial<Record<BrandIconName, LogoComponent>> = {}
for (const n of BRAND_ICON_NAMES) {
  DEFAULT_LOGOS[n] = lazyLogo(n, DEFAULT_VARIANT[n])
  if (MONO_NAMES.has(n)) MONO_LOGOS[n] = lazyLogo(n, 'mono')
}

export interface BrandIconProps extends SVGProps<SVGSVGElement> {
  /** Which brand mark to render. */
  name: BrandIconName
  /** Single-colour mark that follows currentColor, when the brand has one. */
  mono?: boolean
  /** The mark sits on a white tile, so it must not be lightened in dark mode. */
  onLight?: boolean
}

// Renders a single brand/service logo. Size via a Tailwind `size-*`
// class on `className`; `aria-hidden="true"` by default since the mark
// is normally paired with a visible text label.
export function BrandIcon({
  name,
  mono = false,
  onLight = false,
  'aria-hidden': ariaHidden,
  ...props
}: BrandIconProps) {
  const monoLogo = mono ? MONO_LOGOS[name] : undefined
  const Logo = monoLogo ?? DEFAULT_LOGOS[name]
  // A mono mark already follows the text colour.
  const className = [
    props.className,
    monoLogo || onLight ? '' : DARK_MARK_CLASS[name],
    !monoLogo && WHITE_MARKS.has(name)
      ? onLight
        ? 'brightness-0'
        : 'brightness-0 dark:brightness-100'
      : '',
  ]
    .filter(Boolean)
    .join(' ')
  // A name from the wire that this build has no mark for renders blank, not a crash.
  if (!Logo) {
    return (
      <span
        aria-hidden="true"
        className={`inline-block ${props.className ?? ''}`}
      />
    )
  }
  return (
    <Suspense
      fallback={
        <span
          aria-hidden="true"
          className={`inline-block ${props.className ?? ''}`}
        />
      }
    >
      <Logo
        aria-hidden={ariaHidden ?? 'true'}
        {...props}
        className={className}
      />
    </Suspense>
  )
}
