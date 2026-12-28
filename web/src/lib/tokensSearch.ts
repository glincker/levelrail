import type { StatusFilter } from '@/components/tokens/TokensToolbar'
import type { TokenKind, TokenSort } from '@/types/tokenList'

export interface TokensSearch {
  status?: StatusFilter
  q?: string
  kind?: TokenKind | ''
  ability?: string
  sort?: TokenSort
}

const STATUSES: StatusFilter[] = ['expiring', 'expired', 'revoked', 'all']
const KINDS: TokenKind[] = ['emergency', 'agent', 'system', 'user']
const SORTS: TokenSort[] = ['last_used', 'expires', 'name']

// Defaults are left out so a plain link stays plain.
export function parseTokensSearch(
  search: Record<string, unknown>,
): TokensSearch {
  const out: TokensSearch = {}
  const status = STATUSES.find((v) => v === search.status)
  const kind = KINDS.find((v) => v === search.kind)
  const sort = SORTS.find((v) => v === search.sort)
  if (status) out.status = status
  if (kind) out.kind = kind
  if (sort) out.sort = sort
  if (typeof search.q === 'string' && search.q) out.q = search.q
  if (typeof search.ability === 'string' && search.ability) {
    out.ability = search.ability
  }
  return out
}

// ref: 3523b91d9b00
