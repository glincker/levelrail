import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import type { SharedEnvScope } from '../../queries/sharedEnv'
import { usageCount, useSharedEnvUsage } from '../../queries/sharedEnvUsage'
import { SharedEnvUsedBy } from './SharedEnvUsedBy'

// Confirm for removing keys apps still inherit; mounted only while asking.
export function SharedEnvInUseDialog({
  scope,
  id,
  keys,
  isPending,
  errorMessage,
  onCancel,
  onConfirm,
}: {
  scope: SharedEnvScope
  id: string
  keys: string[]
  isPending: boolean
  errorMessage?: string
  onCancel: () => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('environments')
  const query = useSharedEnvUsage(scope, id)
  const used = (query.data ?? []).filter(
    (u) => keys.includes(u.key) && usageCount(u) > 0,
  )
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onCancel()
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('sharedUsage.confirmTitle')}
          </DialogTitle>
          <DialogDescription>{t('sharedUsage.confirmBody')}</DialogDescription>
        </DialogHeader>
        {query.isLoading ? (
          <p className="text-sm text-muted-foreground">
            {t('sharedUsage.loading')}
          </p>
        ) : null}
        {query.error ? (
          <p role="alert" className="text-sm text-destructive">
            {query.error.message}
          </p>
        ) : null}
        <ul className="max-h-60 space-y-2 overflow-auto">
          {used.map((u) => (
            <li key={u.key} className="flex flex-col text-sm">
              <span className="font-mono">{u.key}</span>
              <SharedEnvUsedBy usage={u} />
            </li>
          ))}
        </ul>
        {errorMessage ? (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage}
          </p>
        ) : null}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onCancel}>
            {t('sharedUsage.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={isPending || query.isLoading}
            onClick={onConfirm}
          >
            {t('sharedUsage.confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// ref: 4624ee9cee64
