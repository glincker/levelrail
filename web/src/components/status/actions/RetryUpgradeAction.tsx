import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import {
  selfUpgradeAttemptsQueryOptions,
  useAttemptAction,
  useStartingUpgrade,
} from '@/queries/selfUpgrade'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RetryUpgradeAction({ feed }: FixActionProps) {
  const isRoot = useIsRoot()
  const attempt = feed.params?.attempt
  // A "went back" row has history and no attempt, so there is nothing to retry.
  if (!isRoot || !attempt) return null
  return (
    <Retry
      id={attempt}
      version={feed.params?.target ?? feed.subject}
      link={feed.link}
    />
  )
}

function Retry({
  id,
  version,
  link,
}: {
  id: string
  version: string
  link: string
}) {
  const { t } = useTranslation('statusFix')
  const router = useRouter()
  const { data } = useQuery(selfUpgradeAttemptsQueryOptions(false))
  const act = useAttemptAction()
  const starting = useStartingUpgrade() !== null
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  const retryable = data?.find((a) => a.id === id)?.failure?.retryable
  // A refusal can flip retryable, the open dialog must still show why.
  if (!retryable && !open) return null
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={starting}
        aria-label={t('upgrade.label', { version })}
        onClick={() => {
          act.reset()
          setOpen(true)
        }}
      >
        {t('upgrade.button')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('upgrade.confirmTitle', { version })}
        description={t('upgrade.confirmBody')}
        confirmLabel={t('upgrade.button')}
        pending={act.isPending || starting}
        error={act.error?.message ?? null}
        onConfirm={() => {
          // Never skips the restore check or confirms a data delete.
          act.mutate(
            { id, action: 'retry' },
            {
              onSuccess: () => {
                setOpen(false)
                toast.add({ title: t('upgrade.started'), type: 'success' })
                refresh()
              },
            },
          )
        }}
      >
        {act.error && link ? (
          <Button
            type="button"
            size="sm"
            variant="link"
            onClick={() => {
              router.history.push(link)
            }}
          >
            {t('upgrade.openUpdates')}
          </Button>
        ) : null}
      </ConfirmDialog>
    </>
  )
}

// ref: 32bc60bd92c8
