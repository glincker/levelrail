// RFC 1035 caps one DNS label at 63 characters; the server rejects longer names.
const MAX_DNS_LABEL = 63
const HASH_LEN = 6

function shortHash(input: string): string {
  let h = 5381
  for (const ch of input) h = (Math.imul(h, 33) + ch.charCodeAt(0)) >>> 0
  return h.toString(36).padStart(HASH_LEN, '0').slice(-HASH_LEN)
}

// Truncated labels end in a hash of the full text so two long names that share
// a prefix stay distinct.
export function dnsLabel(raw: string): string {
  const clean = raw
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
  if (clean.length <= MAX_DNS_LABEL) return clean
  const head = clean.slice(0, MAX_DNS_LABEL - HASH_LEN - 1).replace(/-+$/g, '')
  return `${head}-${shortHash(clean)}`
}

export function defaultTemplateDomain(
  slug: string,
  service: string,
  index: number,
  baseDomain: string,
): string {
  if (!baseDomain) return ''
  const label = dnsLabel(index === 0 ? slug : `${slug}-${service}`)
  return label ? `${label}.${baseDomain}` : ''
}

// ref: 5fc585c88514
