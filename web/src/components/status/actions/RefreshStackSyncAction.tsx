import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { stackSyncQueryOptions, useRefreshStackSync } from '@/queries/stackSync'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RefreshStackSyncAction({ feed }: FixActionProps) {
  const stack = feed.params?.stack ?? feed.subject
  return useAbilities().can('root') ? <Refresh stack={stack} /> : null
}

function Refresh({ stack }: Readonly<{ stack: string }>) {
  const { t } = useTranslation('statusFix')
  const sync = useQuery(stackSyncQueryOptions(stack))
  const refresh = useRefreshStackSync(stack)
  const done = useRefreshFeed()
  const [confirming, setConfirming] = useState(false)
  const [checking, setChecking] = useState(false)
  const [checkError, setCheckError] = useState<Error | null>(null)
  // With apply on a refresh also applies, so that stays on the stack page.
  if (!confirming && sync.data?.config?.apply !== false) return null

  const post = () => {
    refresh.mutate(undefined, {
      onSuccess: () => {
        setConfirming(false)
        done()
      },
    })
  }
  // The cached config can be old: read it again before posting.
  const check = async () => {
    setChecking(true)
    setCheckError(null)
    const latest = await sync.refetch()
    setChecking(false)
    const config = latest.data?.config
    if (latest.error || !config) setCheckError(latest.error)
    else if (config.apply) setConfirming(true)
    else post()
  }
  return (
    <>
      <Button
        size="sm"
        disabled={checking || refresh.isPending}
        aria-label={t('stackSync.label', { name: stack })}
        onClick={() => {
          void check()
        }}
      >
        {t('stackSync.button')}
      </Button>
      {confirming ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setConfirming(false)
          }}
          title={t('stackSync.confirmTitle', { name: stack })}
          description={t('stackSync.confirmBody')}
          confirmLabel={t('stackSync.confirm')}
          pending={refresh.isPending}
          error={refresh.error?.message}
          onConfirm={post}
        />
      ) : null}
      <ActionError error={checkError ?? refresh.error} />
    </>
  )
}

// ref: c7718f4f77b2
