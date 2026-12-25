import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  isUnverifiedUrlConflict,
  needsDashboardUrlConfirm,
  type useUpdateDashboardUrl,
} from '@/queries/dashboardUrl'

/** Asks before a dashboard URL save that would strand passkeys or that the server cannot check. */
export function PasskeyResetConfirm({
  update,
  onSaved,
}: {
  update: ReturnType<typeof useUpdateDashboardUrl>
  onSaved?: () => void
}) {
  const { t } = useTranslation('passkeys')
  const pending = update.variables
  const unverified = isUnverifiedUrlConflict(update.error)
  return (
    <ConfirmDialog
      open={needsDashboardUrlConfirm(update.error)}
      onOpenChange={(open) => {
        if (!open) update.reset()
      }}
      title={t(unverified ? 'urlUnverified.title' : 'urlChange.title')}
      consequences={
        unverified
          ? [t('urlUnverified.body'), t('urlUnverified.recovery')]
          : [t('urlChange.body'), t('urlChange.fallback')]
      }
      confirmLabel={t('urlChange.confirm')}
      cancelLabel={t('urlChange.cancel')}
      tone="destructive"
      onConfirm={() => {
        if (!pending) return
        update.mutate(
          {
            ...pending,
            ...(unverified
              ? { accept_unverified: true }
              : { accept_passkey_reset: true }),
          },
          { onSuccess: onSaved },
        )
      }}
    />
  )
}
