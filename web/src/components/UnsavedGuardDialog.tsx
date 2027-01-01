import { useTranslation } from 'react-i18next'
import { useBlocker } from '@tanstack/react-router'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

/** Narrows which in-app navigations are blocked while dirty. */
export type ShouldBlockNav = (nav: {
  current: { pathname: string }
  next: { pathname: string }
}) => boolean

export function UnsavedGuardDialog({
  isDirty,
  shouldBlock,
}: Readonly<{ isDirty: boolean; shouldBlock?: ShouldBlockNav }>) {
  const { t } = useTranslation('common')
  const blocker = useBlocker({
    shouldBlockFn: (nav) => shouldBlock?.(nav) ?? true,
    disabled: !isDirty,
    enableBeforeUnload: false,
    withResolver: true,
  })
  return (
    <ConfirmDialog
      open={blocker.status === 'blocked'}
      onOpenChange={(open) => {
        if (!open && blocker.status === 'blocked') blocker.reset()
      }}
      title={t('unsavedGuard.title')}
      description={t('unsavedGuard.description')}
      confirmLabel={t('unsavedGuard.discard')}
      cancelLabel={t('unsavedGuard.keep')}
      tone="destructive"
      onConfirm={() => {
        if (blocker.status === 'blocked') blocker.proceed()
      }}
    />
  )
}
