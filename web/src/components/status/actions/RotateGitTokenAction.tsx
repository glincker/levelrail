import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { RotateGitTokenDialog } from '@/components/settings/git/RotateGitTokenDialog'
import { useIsRoot } from '@/hooks/useIsRoot'
import { gitConnectionsQueryOptions } from '@/queries/gitConnections'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RotateGitTokenAction({ feed }: FixActionProps) {
  const isRoot = useIsRoot()
  const id = feed.params?.connection_id
  // Hosts that cannot self rotate need a pasted token, so the row link stays.
  if (!isRoot || !id || feed.params?.can_rotate !== 'true') return null
  return <Rotate id={id} />
}

function Rotate({ id }: { id: string }) {
  const { t } = useTranslation('gitConnect')
  // Not the suspense hook: one row must not suspend the whole page.
  const { data } = useQuery(gitConnectionsQueryOptions())
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  const connection = data?.find((c) => c.id === id)
  if (!connection) return null

  return (
    <>
      <Button
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('rotate.confirm')}
      </Button>
      <RotateGitTokenDialog
        connection={connection}
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) refresh()
        }}
      />
    </>
  )
}

// ref: 6cba6c97ba84
