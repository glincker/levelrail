import { useMemo } from 'react'
import { useAppListOptional } from '../../queries/apps'
import { useDatabases } from '../../queries/databases'

export interface OwnerMarks {
  images: ReadonlyMap<string, string>
  engines: ReadonlyMap<string, string>
}

// The database list is only needed once a volume is owned by one.
export function useOwnerMarks(hasDatabaseOwner: boolean): OwnerMarks {
  const apps = useAppListOptional().data
  const databases = useDatabases(hasDatabaseOwner).data
  return useMemo(
    () => ({
      images: new Map((apps ?? []).map((a) => [a.name, a.image])),
      engines: new Map((databases ?? []).map((d) => [d.name, d.engine])),
    }),
    [apps, databases],
  )
}

// ref: bc6c374bc9a2
