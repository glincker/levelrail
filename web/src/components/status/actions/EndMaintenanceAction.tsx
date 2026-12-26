import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useClearDomainMaintenance } from '@/queries/domainMaintenance'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function EndMaintenanceAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const app = feed.params?.app ?? ''
  const domain = feed.params?.domain ?? feed.subject
  const clear = useClearDomainMaintenance(app, domain)
  const refresh = useRefreshFeed()
  const allowed = useAbilities().can('deploy')
  const [open, setOpen] = useState(false)
  // A domain no app owns has no per-app route to end it.
  if (!allowed || !app) return null
  return (
    <>
      <Button
        size="sm"
        aria-label={t('maintenance.label', { domain })}
        onClick={() => {
          clear.reset()
          setOpen(true)
        }}
      >
        {t('maintenance.button')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('maintenance.confirmTitle', { domain })}
        description={t('maintenance.confirmBody')}
        confirmLabel={t('maintenance.button')}
        pending={clear.isPending}
        error={clear.error?.message}
        onConfirm={() => {
          clear.mutate(undefined, {
            onSuccess: () => {
              setOpen(false)
              refresh()
            },
          })
        }}
      />
    </>
  )
}

// ref: 626b417c3fbf
