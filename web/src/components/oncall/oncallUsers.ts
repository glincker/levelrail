import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { userListQueryOptions, type UserResource } from '../../queries/users'

export const PERSON_COLORS = [
  'bg-[var(--chart-series-1)]',
  'bg-[var(--chart-series-2)]',
  'bg-[var(--chart-series-3)]',
  'bg-[var(--chart-series-4)]',
  'bg-[var(--chart-series-5)]',
  'bg-[var(--chart-series-6)]',
] as const

// Non-suspense on purpose: a viewer who cannot list users still sees raw ids.
export function useOnCallPeople() {
  const { data } = useQuery({ ...userListQueryOptions(), retry: false })
  const users = useMemo<UserResource[]>(() => data ?? [], [data])
  const nameOf = useMemo(() => {
    const byId = new Map(
      users.map((u) => [u.id, u.display_name || u.email] as const),
    )
    return (id: string) => byId.get(id) ?? id
  }, [users])
  return { users, nameOf }
}

// ref: ae3fd63f966a
