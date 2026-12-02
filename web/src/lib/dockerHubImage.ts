// An image reference is browsable on Docker Hub when it has no registry host
// (a first segment with a dot or colon) or names docker.io explicitly.
const HUB_PREFIXES = ['docker.io/', 'index.docker.io/', 'registry-1.docker.io/']

export function splitImageTag(ref: string): { base: string; tag: string } {
  const trimmed = ref.trim()
  const digest = trimmed.indexOf('@')
  const noDigest = digest === -1 ? trimmed : trimmed.slice(0, digest)
  const colon = noDigest.lastIndexOf(':')
  if (colon === -1 || noDigest.slice(colon).includes('/')) {
    return { base: noDigest, tag: '' }
  }
  return { base: noDigest.slice(0, colon), tag: noDigest.slice(colon + 1) }
}

// Returns the name to send to the tags API, or '' when the reference points at
// another registry or is empty.
export function dockerHubBrowseName(ref: string): string {
  let { base } = splitImageTag(ref)
  base = base.toLowerCase()
  for (const prefix of HUB_PREFIXES) {
    if (base.startsWith(prefix)) base = base.slice(prefix.length)
  }
  const first = base.split('/')[0] ?? ''
  if (!base || first.includes('.') || first.includes(':')) return ''
  return base.split('/').length > 2 ? '' : base
}

export function withImageTag(ref: string, tag: string): string {
  return `${splitImageTag(ref).base}:${tag}`
}
