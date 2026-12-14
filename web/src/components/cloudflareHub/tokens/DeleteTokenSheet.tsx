import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  useDeleteCfToken,
  type ManagedToken,
} from '../../../queries/cloudflareTokens'
import { tokenErrorMessage } from './tokenModel'

export function DeleteTokenSheet({
  token,
  onClose,
}: Readonly<{ token: ManagedToken; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const del = useDeleteCfToken()
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(tokenErrorMessage(e, t)),
  )
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await del.mutateAsync(token.id)
      toast.add({ type: 'success', title: t('tokens.deleted') })
      onClose()
    })
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('tokens.deleteTitle')}</SheetTitle>
          <SheetDescription>
            {t('tokens.deleteBody', { name: token.name })}
          </SheetDescription>
        </SheetHeader>
        <div className="px-4 pb-4" aria-live="polite">
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={del.isPending}
            onClick={apply}
          >
            {t('tokens.deleteConfirm')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: 1689cf475392
