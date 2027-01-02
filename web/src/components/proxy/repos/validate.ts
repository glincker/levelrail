// Mirrors the server rules in proxyrepo.Validate so a mistake shows while typing.
// The server stays the authority; these only choose the sentence to show.
import type { GitProviderConnection } from '../../../types/gitConnections'

const NAME = /^[a-z0-9][a-z0-9-]{0,62}$/
const BRANCH = /^[A-Za-z0-9._][A-Za-z0-9._/-]{0,199}$/

function parseURL(raw: string): URL | null {
  try {
    return new URL(raw.trim())
  } catch {
    return null
  }
}

export function nameError(name: string, taken: readonly string[]) {
  if (!NAME.test(name.trim())) return 'invalid.name'
  return taken.includes(name.trim()) ? 'invalid.nameTaken' : null
}

export function urlError(raw: string) {
  const u = parseURL(raw)
  if (!u || u.protocol !== 'https:' || u.username || u.password || u.search) {
    return 'invalid.repo_url'
  }
  return null
}

export function branchError(branch: string) {
  if (!branch) return null
  return BRANCH.test(branch) && !branch.includes('..') ? null : 'invalid.branch'
}

export function pathError(path: string) {
  const segments = path.split('/')
  if (
    path.startsWith('/') ||
    path.includes('\\') ||
    segments.includes('..') ||
    segments[0] === '.git'
  ) {
    return 'invalid.path'
  }
  return null
}

// A credential is only ever sent to the host it belongs to.
export function connectionsFor(
  repoURL: string,
  connections: readonly GitProviderConnection[],
) {
  const repo = parseURL(repoURL)
  if (!repo || repo.protocol !== 'https:') return []
  return connections.filter((c) => {
    const inst = parseURL(c.instance_url)
    return (
      inst !== null &&
      inst.hostname === repo.hostname &&
      (inst.port || (inst.protocol === 'http:' ? '80' : '')) === repo.port
    )
  })
}

// ref: f6137bc58e7c
