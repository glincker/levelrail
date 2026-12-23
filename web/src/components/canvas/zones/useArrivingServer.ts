import { useEffect, useState } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import type { ZoneServer } from './zoneModel'

// The server named by ?arriving (node id or name). It may not be listed yet,
// so the param stays until it shows up, then the highlight is kept in state.
export function useArrivingServer(servers: ZoneServer[]): string | null {
  const search = useSearch({ strict: false })
  const navigate = useNavigate()
  const wanted = (search as Record<string, unknown>).arriving
  const found =
    typeof wanted === 'string'
      ? servers.find((s) => s.id === wanted || s.name === wanted)?.id
      : undefined
  const [arrived, setArrived] = useState<string | null>(null)
  if (found !== undefined && found !== arrived) setArrived(found)

  useEffect(() => {
    if (found === undefined) return
    void navigate({
      to: '.',
      replace: true,
      search: (prev: Record<string, unknown>) => ({
        ...prev,
        arriving: undefined,
      }),
    })
  }, [found, navigate])

  return arrived
}

// ref: e0ca90c5694a
