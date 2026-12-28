import type { ImportPlatform } from '../queries/platformImport'

export interface ImportSourceConfig {
  id: ImportPlatform
  label: string
  tokenKey?: 'tokenApi' | 'tokenKey' | 'tokenPassword' | 'tokenAccess'
  // Hosted platforms default to their public API, so the URL can stay empty.
  urlPlaceholderKey?:
    | 'herokuUrlPlaceholder'
    | 'vercelUrlPlaceholder'
    | 'portainerUrlPlaceholder'
    | 'hostedUrlPlaceholder'
  urlOptional?: boolean
  // A file source takes pasted content instead of a URL and token.
  paste?: boolean
}

export const IMPORT_SOURCES: readonly ImportSourceConfig[] = [
  { id: 'coolify', label: 'Coolify', tokenKey: 'tokenApi' },
  { id: 'dokploy', label: 'Dokploy', tokenKey: 'tokenKey' },
  { id: 'caprover', label: 'CapRover', tokenKey: 'tokenPassword' },
  {
    id: 'heroku',
    label: 'Heroku',
    tokenKey: 'tokenKey',
    urlOptional: true,
    urlPlaceholderKey: 'herokuUrlPlaceholder',
  },
  {
    id: 'vercel',
    label: 'Vercel',
    tokenKey: 'tokenAccess',
    urlOptional: true,
    urlPlaceholderKey: 'vercelUrlPlaceholder',
  },
  {
    id: 'portainer',
    label: 'Portainer',
    tokenKey: 'tokenKey',
    urlPlaceholderKey: 'portainerUrlPlaceholder',
  },
  {
    id: 'digitalocean',
    label: 'DigitalOcean',
    tokenKey: 'tokenApi',
    urlOptional: true,
    urlPlaceholderKey: 'hostedUrlPlaceholder',
  },
  { id: 'nomad', label: 'Nomad', paste: true },
  {
    id: 'netlify',
    label: 'Netlify',
    tokenKey: 'tokenApi',
    urlOptional: true,
    urlPlaceholderKey: 'hostedUrlPlaceholder',
  },
  { id: 'easypanel', label: 'Easypanel', paste: true },
  {
    id: 'fly',
    label: 'Fly.io',
    tokenKey: 'tokenApi',
    urlOptional: true,
    urlPlaceholderKey: 'hostedUrlPlaceholder',
  },
  {
    id: 'railway',
    label: 'Railway',
    tokenKey: 'tokenApi',
    urlOptional: true,
    urlPlaceholderKey: 'hostedUrlPlaceholder',
  },
  { id: 'ecs', label: 'AWS ECS', paste: true },
]

export function importSource(id: ImportPlatform): ImportSourceConfig {
  return (
    IMPORT_SOURCES.find((s) => s.id === id) ??
    (IMPORT_SOURCES[0] as ImportSourceConfig)
  )
}

// ref: f1f77ccd2d9d
