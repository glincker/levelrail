import { useEffect } from 'react'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  useUndoPromotion,
  type EnvironmentPromotion,
} from '../../queries/environmentPromotions'
import { shortDigest } from './promotionDigest'

// Dry run first so the operator sees what comes back before anything moves.
export function UndoPromotionDialog({
  envId,
  promotion,
  onClose,
}: Readonly<{
  envId: string
  promotion: EnvironmentPromotion
  onClose: () => void
}>) {
  const t = useUntypedNamespaceT('environments')
  const undo = useUndoPromotion(envId)
  const { mutate } = undo

  useEffect(() => {
    mutate({ promotionId: promotion.id, dryRun: true })
  }, [mutate, promotion.id])

  const plan = undo.data?.dry_run === true ? undo.data : undefined
  const done = undo.data?.dry_run === false ? undo.data : undefined
  const failure = undo.error?.message

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('promotions.undo.title')}</DialogTitle>
          <DialogDescription>
            {done || failure
              ? t('promotions.undo.summary')
              : t('promotions.undo.description')}
          </DialogDescription>
        </DialogHeader>

        {failure ? (
          <Alert variant="destructive" role="alert">
            <AlertDescription>{failure}</AlertDescription>
          </Alert>
        ) : null}

        {done ? (
          <p role="status" className="text-sm">
            {done.needs_approval
              ? t('promotions.undo.requested', { count: done.pending })
              : t('promotions.undo.restored', { count: done.restored })}
          </p>
        ) : plan ? (
          <div className="space-y-2">
            <ul className="max-h-60 space-y-1 overflow-auto text-sm">
              {plan.apps.map((a) => (
                <li key={a.app} className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs">{a.app}</span>
                  <span className="inline-flex items-center gap-1 font-mono text-xs text-muted-foreground">
                    {shortDigest(a.from_digest, a.from_image)}
                    <ArrowRightGlassIcon className="size-3.5" aria-hidden />
                    {shortDigest(a.to_digest, a.to_image)}
                  </span>
                </li>
              ))}
            </ul>
            {plan.needs_approval ? (
              <Badge variant="warning">{t('promotions.undo.approval')}</Badge>
            ) : null}
          </div>
        ) : failure ? null : (
          <p className="text-sm text-muted-foreground">
            {t('promotions.undo.loading')}
          </p>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {done ? t('promotions.undo.close') : t('promotions.undo.cancel')}
          </Button>
          {done ? null : (
            <Button
              disabled={!plan || undo.isPending}
              onClick={() => {
                mutate({ promotionId: promotion.id, dryRun: false })
              }}
            >
              {plan?.needs_approval
                ? t('promotions.undo.request')
                : t('promotions.undo.confirm')}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// ref: 4c90410206aa
