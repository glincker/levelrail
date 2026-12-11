import { orderIds } from '@/lib/navPrefs'

/** The user's own changes; they always win over the mode's ranking. */
export interface Delta {
  order?: readonly string[]
  primary?: readonly string[]
  more?: readonly string[]
  hidden?: readonly string[]
}

export interface Ranking {
  order?: readonly string[]
  more?: readonly string[]
}

export interface Arranged<T extends string> {
  primary: T[]
  more: T[]
  hidden: T[]
}

// Order only: every id comes back, ranked ones first.
export function rankFirst<T extends string>(
  ids: readonly T[],
  order: readonly string[] | undefined,
): T[] {
  return order ? (orderIds(ids, order) as T[]) : [...ids]
}

// primary, more and hidden always add up to ids, so nothing can disappear.
export function arrange<T extends string>(
  ids: readonly T[],
  ranking: Ranking = {},
  user: Delta = {},
): Arranged<T> {
  const out: Arranged<T> = { primary: [], more: [], hidden: [] }
  for (const id of rankFirst(rankFirst(ids, ranking.order), user.order)) {
    if (user.hidden?.includes(id)) out.hidden.push(id)
    else if (
      user.more?.includes(id) ||
      (ranking.more?.includes(id) && !user.primary?.includes(id))
    )
      out.more.push(id)
    else out.primary.push(id)
  }
  return out
}

// ref: 3ba570872ccc
