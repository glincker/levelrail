import { useTranslation } from 'react-i18next'
import { ModalShell } from '@/components/ui/modal-shell'
import { closeCopyRetry, useCopyRetry } from '../../lib/copyRetry'
import { useDatabaseCopies } from '../../queries/migration'
import { CopyForm } from '../MigrationDataCard'

/** CopyRetryDialog retries a failed data copy in place: the source is prefilled, only the password is needed again. */
export function CopyRetryDialog() {
  const { t } = useTranslation('dashboard')
  const database = useCopyRetry()
  const copies = useDatabaseCopies()
  const db = copies.data?.find((c) => c.database === database)
  return (
    <ModalShell
      open={database !== null}
      onOpenChange={(open) => {
        if (!open) closeCopyRetry()
      }}
      size="md"
      title={t('copyRetry.title', { name: database ?? '' })}
      subtitle={t('copyRetry.description')}
      focusBody
    >
      <div className="grid gap-4">
        {db ? (
          <CopyForm db={db} onDone={closeCopyRetry} />
        ) : (
          <p className="text-sm text-muted-foreground">
            {copies.isPending ? t('copyRetry.loading') : t('copyRetry.missing')}
          </p>
        )}
      </div>
    </ModalShell>
  )
}
