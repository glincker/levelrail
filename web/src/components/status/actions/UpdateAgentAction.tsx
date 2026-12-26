import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useUpdateAgentAnyway } from '@/queries/nodeInsight'

/** Queues one agent update. The route overrides a hold, so it asks first. */
export function UpdateAgentAction({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('statusFix')
  const update = useUpdateAgentAnyway()
  const allowed = useAbilities().can('root')
  const [open, setOpen] = useState(false)
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        disabled={update.isSuccess}
        onClick={() => {
          update.reset()
          setOpen(true)
        }}
      >
        {t('agent.button')}
      </Button>
      {update.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('agent.queued')}
        </span>
      ) : null}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('agent.confirmTitle')}
        description={t('agent.confirmBody')}
        confirmLabel={t('agent.button')}
        pending={update.isPending}
        error={update.error?.message}
        onConfirm={() => {
          update.mutate(nodeId, {
            onSuccess: () => {
              setOpen(false)
            },
          })
        }}
      />
    </>
  )
}

// ref: 07dd0da6b1d7
