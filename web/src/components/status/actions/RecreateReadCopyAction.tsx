import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import { apiRequest } from '@/lib/apiRequest'
import { databaseKeys } from '@/queries/databases'
import type { DatabaseCopy } from '@/queries/databaseReadCopies'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

const POLL_MS = 5_000
const REMOVING = ['removing', 'removing_forced']

export function RecreateReadCopyAction({ feed }: FixActionProps) {
  const isRoot = useIsRoot()
  const node = feed.params?.node
  if (!isRoot || !node) return null
  return <Recreate database={feed.subject} node={node} />
}

function Recreate({ database, node }: { database: string; node: string }) {
  const { t } = useTranslation('statusFix')
  const queryClient = useQueryClient()
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  const path = `/api/v1/databases/${encodeURIComponent(database)}/copies`

  // One mutation, so the add still happens if the row leaves the list meanwhile.
  const recreate = useMutation({
    meta: { errorToast: false },
    mutationFn: async () => {
      await apiRequest(`${path}/${encodeURIComponent(node)}`, {
        method: 'DELETE',
        fallbackMessage: 'remove read copy failed',
      })
      for (;;) {
        const body = await apiRequest<{ copies?: DatabaseCopy[] | null }>(
          path,
          { fallbackMessage: 'load read copies failed' },
        )
        const old = body.copies?.find((c) => c.node_id === node)
        if (!old) break
        if (!REMOVING.includes(old.state)) {
          throw new Error(old.message || t('copy.notRemoved'))
        }
        await new Promise((resolve) => setTimeout(resolve, POLL_MS))
      }
      await apiRequest(path, {
        method: 'POST',
        body: { node_id: node },
        fallbackMessage: 'add read copy failed',
      })
    },
    onSuccess: () => {
      setOpen(false)
      toast.add({
        title: t('copy.started', { name: database }),
        type: 'success',
      })
    },
    onSettled: () => {
      void queryClient.invalidateQueries({
        queryKey: [...databaseKeys.all, 'read-copies', database],
      })
      refresh()
    },
  })

  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={recreate.isPending}
        aria-label={t('copy.label', { name: database })}
        onClick={() => {
          recreate.reset()
          setOpen(true)
        }}
      >
        {recreate.isPending ? t('copy.working') : t('copy.button')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('copy.confirmTitle', { name: database })}
        description={t('copy.confirmBody')}
        confirmLabel={t('copy.button')}
        pendingLabel={t('copy.working')}
        pending={recreate.isPending}
        error={recreate.error?.message ?? null}
        onConfirm={() => {
          recreate.mutate()
        }}
      />
    </>
  )
}

// ref: 234e4549645a
