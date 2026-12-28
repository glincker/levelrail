import type { BrandIconName } from '../components/BrandIcon'

export const WIZARD_SOURCES = [
  'coolify',
  'dokploy',
  'caprover',
  'dokku',
  'compose',
  'docker',
  'ssh',
] as const
export type WizardSource = (typeof WIZARD_SOURCES)[number]

export const DIRECT_SOURCES = [
  'heroku',
  'vercel',
  'portainer',
  'digitalocean',
  'ecs',
  'nomad',
  'netlify',
  'easypanel',
  'fly',
  'railway',
] as const
export type DirectSource = (typeof DIRECT_SOURCES)[number]

export type MigrateSource = WizardSource | DirectSource | 'databases'

export const MIGRATE_SOURCES: readonly MigrateSource[] = [
  ...WIZARD_SOURCES,
  ...DIRECT_SOURCES,
  'databases',
]

export const SOURCE_MARKS: Record<MigrateSource, BrandIconName> = {
  coolify: 'coolify',
  dokploy: 'dokploy',
  caprover: 'caprover',
  dokku: 'dokku',
  compose: 'docker',
  docker: 'docker',
  ssh: 'docker',
  heroku: 'heroku',
  vercel: 'vercel',
  portainer: 'portainer',
  digitalocean: 'digitalocean',
  ecs: 'aws',
  railway: 'railway',
  fly: 'fly-io',
  easypanel: 'easypanel',
  netlify: 'netlify',
  nomad: 'nomad',
  databases: 'postgres',
}

// Docs page per source, as /migrate-from-<slug>. Databases have no page of their own.
export const SOURCE_DOCS: Partial<Record<MigrateSource, string>> = {
  coolify: 'coolify',
  dokploy: 'dokploy',
  caprover: 'caprover',
  dokku: 'dokku',
  compose: 'docker-compose',
  docker: 'docker-compose',
  ssh: 'dokku',
  heroku: 'heroku',
  vercel: 'vercel',
  portainer: 'portainer',
}

export function isMigrateSource(v: unknown): v is MigrateSource {
  return MIGRATE_SOURCES.some((s) => s === v)
}

export function isWizardSource(v: MigrateSource): v is WizardSource {
  return WIZARD_SOURCES.some((s) => s === v)
}

export function isDirectSource(v: MigrateSource): v is DirectSource {
  return DIRECT_SOURCES.some((s) => s === v)
}

/** sessionPlatform is the platform name the control plane stores for a source. */
export function sessionPlatform(source: WizardSource): string {
  return source === 'ssh' ? 'docker-ssh' : source
}

/** safeOrigin drops credentials, path and query so a copied command can't leak them. */
export function safeOrigin(url: string | undefined): string | null {
  if (!url) return null
  try {
    const u = new URL(url)
    return u.protocol === 'http:' || u.protocol === 'https:' ? u.origin : null
  } catch {
    return null
  }
}

/** importPlanCommand is the read-only CLI command that starts a migration. */
export function importPlanCommand(
  cli: string,
  source: WizardSource,
  sourceUrl?: string,
): string {
  const base = `${cli} import apps --from ${sessionPlatform(source)}`
  switch (source) {
    case 'docker':
      return `${base} --snapshot inspect.json --plan`
    case 'compose':
      return `${base} --snapshot docker-compose.yml --plan`
    case 'dokku':
      return `${base} --app-name APP --snapshot dokku-env.txt --plan`
    case 'ssh':
      return `${base} --ssh user@host --ssh-key PATH_TO_KEY --plan`
    default: {
      const url = safeOrigin(sourceUrl) ?? `https://${source}.example.com`
      return `${base} --url ${url} --plan`
    }
  }
}

// ref: b1e346aa5bee
