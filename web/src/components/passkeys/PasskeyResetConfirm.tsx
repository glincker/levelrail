import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  isPasskeyResetConflict,
  type useUpdateDashboardUrl,
} from '@/queries/dashboardUrl'

/** Asks before a dashboard URL save that would strand registered passkeys. */
export function PasskeyResetConfirm({
  update,
  onSaved,
}: {
  update: ReturnType<typeof useUpdateDashboardUrl>
  onSaved?: () => void
}) {
  const { t } = useTranslation('passkeys')
  const pending = update.variables
  return (
    <ConfirmDialog
      open={isPasskeyResetConflict(update.error)}
      onOpenChange={(open) => {
        if (!open) update.reset()
      }}
      title={t('urlChange.title')}
      consequences={[t('urlChange.body'), t('urlChange.fallback')]}
      confirmLabel={t('urlChange.confirm')}
      cancelLabel={t('urlChange.cancel')}
      tone="destructive"
      onConfirm={() => {
        if (!pending) return
        update.mutate(
          { ...pending, accept_passkey_reset: true },
          { onSuccess: onSaved },
        )
      }}
    />
  )
}
