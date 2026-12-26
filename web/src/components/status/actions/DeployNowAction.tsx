import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useTriggerDeploy } from '@/queries/deploys'
import { useScheduledDeploys } from '@/queries/scheduledDeploys'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

// Only image schedules can be replayed here; git and promote keep the item's link.
export function DeployNowAction({ feed }: FixActionProps) {
  const { t } = useTranslation('wireActions')
  const app = feed.params?.app ?? feed.subject
  const id = feed.params?.scheduled_deploy_id ?? ''
  const allowed = useAbilities().can('deploy') && id !== ''
  const schedules = useScheduledDeploys(app, allowed)
  const image = schedules.data?.find((d) => d.id === id)?.image ?? ''
  const deploy = useTriggerDeploy(app)
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  if (!allowed) return null
  return (
    <>
      {image ? (
        <Button
          size="sm"
          writeAction
          disabled={deploy.isSuccess}
          aria-label={t('deploy.label', { name: app })}
          onClick={() => {
            deploy.reset()
            setOpen(true)
          }}
        >
          {t('deploy.button')}
        </Button>
      ) : null}
      {deploy.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('deploy.started')}
        </span>
      ) : null}
      <ActionError error={schedules.error} />
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('deploy.confirmTitle', { name: app })}
        description={t('deploy.confirmBody', { image })}
        confirmLabel={t('deploy.button')}
        pending={deploy.isPending}
        error={deploy.error?.message}
        onConfirm={() => {
          deploy.mutate(
            { image, queueWhileOffline: true },
            {
              onSuccess: () => {
                setOpen(false)
                refresh()
              },
            },
          )
        }}
      />
    </>
  )
}

// ref: d1996da2f758
