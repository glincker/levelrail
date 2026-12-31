import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useMissedLogs, useStartLogResend } from '@/queries/logDrainResend'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function SendMissedLogsAction({ feed }: FixActionProps) {
  const { can } = useAbilities()
  const { t } = useTranslation('statusFix')
  const [open, setOpen] = useState(false)
  const app = feed.subject
  if (!can('write:sensitive')) return null
  return (
    <>
      <Button
        size="sm"
        aria-label={t('missedLogs.label', { name: app })}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('missedLogs.button')}
      </Button>
      {open ? (
        <Confirm
          app={app}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </>
  )
}

function Confirm({ app, onClose }: { app: string; onClose: () => void }) {
  const { t } = useTranslation('statusFix')
  // The plan is only read once the button is used.
  const plan = useMissedLogs(app)
  const start = useStartLogResend(app)
  const refresh = useRefreshFeed()
  if (!plan.data) return <ActionError error={plan.error} />
  const { lines, host, max_lines: max, plan_id: planId } = plan.data
  const count = Math.min(lines, max)
  return (
    <ConfirmDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={t('missedLogs.title', { name: app })}
      description={
        host
          ? t('missedLogs.description', { count, host })
          : t('missedLogs.descriptionNoHost', { count })
      }
      confirmLabel={t('missedLogs.button')}
      pending={start.isPending}
      confirmDisabled={count <= 0}
      error={start.error?.message}
      onConfirm={() => {
        start.mutate(planId, {
          onSuccess: () => {
            onClose()
            refresh()
          },
        })
      }}
    />
  )
}

// ref: 072d675cedd3
