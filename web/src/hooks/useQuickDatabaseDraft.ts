import { useEffect, useState } from 'react'
import {
  NO_QUICK_DATABASE,
  quickDatabaseName,
  quickDatabaseProblem,
  type QuickDatabaseDraft,
} from '../lib/quickDatabase'
import { useDatabaseNameFree } from './useDatabaseNameFree'

// The optional database of a create-app form, kept out of its saved draft.
export function useQuickDatabaseDraft(appName: string, open: boolean) {
  const [draft, setDraft] = useState<QuickDatabaseDraft>(NO_QUICK_DATABASE)
  const name = draft.name ?? quickDatabaseName(appName)
  const free = useDatabaseNameFree(name, open && draft.enabled)

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    if (!open) setDraft(NO_QUICK_DATABASE)
  }, [open])

  return {
    draft,
    setDraft,
    name,
    problem: draft.enabled
      ? quickDatabaseProblem(draft.engine, name, free)
      : null,
  }
}

// ref: ad60d71cc493
