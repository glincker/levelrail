import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuthUsername } from '@/hooks/useAuthUsername'
import { useUiMode } from '@/hooks/useUiMode'
import { startLayoutSync } from '@/lib/usage/layoutSync'
import { layoutQueryOptions } from '@/queries/layout'

/** Renders nothing; keeps this browser's layout and the account's in step. */
export default function LayoutSync() {
  useUiMode()
  const username = useAuthUsername()
  const { data } = useQuery(layoutQueryOptions())
  useEffect(() => {
    if (!data || !username) return
    return startLayoutSync(data, username)
  }, [data, username])
  return null
}

// ref: 4121027d5088
