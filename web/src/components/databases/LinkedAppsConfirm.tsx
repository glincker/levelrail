import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useLinkedApps } from './useLinkedApps'

export function RestartDatabaseConfirm({
  name,
  onOpenChange,
  onConfirm,
}: {
  name: string
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('databases')
  const { apps, isPending, isError } = useLinkedApps(name)
  const consequence = isPending
    ? t('detail.stopChecking')
    : isError
      ? t('detail.restartUnknownApps')
      : apps.length > 0
        ? t('detail.restartLinkedApps', { apps: apps.join(', ') })
        : t('detail.stopNoApps')

  return (
    <ConfirmDialog
      open
      onOpenChange={onOpenChange}
      title={t('detail.restartTitle', { name })}
      description={t('detail.restartDescription')}
      consequences={[consequence]}
      confirmLabel={t('detail.restart')}
      confirmDisabled={isPending}
      onConfirm={onConfirm}
    />
  )
}

export function DeleteLinkedApps({ name }: { name: string }) {
  const { t } = useTranslation('databases')
  const { apps, isPending, isError } = useLinkedApps(name)

  return (
    <p className="text-sm text-muted-foreground">
      {isPending
        ? t('detail.stopChecking')
        : isError
          ? t('delete.linkedUnknown')
          : apps.length > 0
            ? t('delete.linkedApps', { apps: apps.join(', ') })
            : t('detail.stopNoApps')}
    </p>
  )
}

// ref: 7fc681d8b848
