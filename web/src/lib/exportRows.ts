import type { BuildRow } from '@/queries/buildCenter'
import type { Deployment } from '@/types/deployment'
import type { ServedToken } from '@/types/tokenList'

// Column names are the API field names, so a file reads the same in every language.
export function deploymentRows(list: readonly Deployment[]): string[][] {
  return [
    ['id', 'app', 'status', 'trigger', 'environment', 'image'],
    ...list.map((d) => [
      d.id,
      d.app,
      d.status,
      d.trigger,
      d.environment,
      d.image,
    ]),
  ]
}

export function buildRows(list: readonly BuildRow[]): string[][] {
  return [
    ['id', 'app', 'status', 'source', 'branch', 'commit_sha', 'started_at'],
    ...list.map((b) => [
      b.id,
      b.app,
      b.status,
      b.source,
      b.branch ?? '',
      b.commit_sha ?? '',
      b.started_at,
    ]),
  ]
}

// Fields are picked one by one: a token value or hash must never reach the file.
export function tokenRows(list: readonly ServedToken[]): string[][] {
  return [
    ['name', 'abilities', 'last_used_at', 'expires_at'],
    ...list.map((t) => [
      t.name,
      t.abilities.join(' '),
      t.last_used_at ?? '',
      t.expires_at ?? '',
    ]),
  ]
}

// ref: 8fe5f755299f
