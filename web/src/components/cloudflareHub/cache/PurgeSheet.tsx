import { useId, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  PURGE_KINDS,
  isInvalidPurge,
  isOutsideZone,
  previewPurge,
  usePurge,
  type PurgeKind,
  type PurgePlan,
} from '../../../queries/cloudflareCache'
import { chipClass } from '../r2/r2Model'
import { cacheErrorMessage, outsideLines, parseLines } from './cacheModel'

const SAMPLE_MAX = 10

export function PurgeSheet({
  zoneId,
  zoneName,
  onClose,
}: Readonly<{ zoneId: string; zoneName: string; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const fieldId = useId()
  const confirmId = useId()
  const [kind, setKind] = useState<PurgeKind>('urls')
  const [text, setText] = useState('')
  const [typed, setTyped] = useState('')
  const [error, setError] = useState('')
  const [fieldError, setFieldError] = useState('')
  const [plan, setPlan] = useState<PurgePlan | null>(null)
  const purge = usePurge(zoneId)
  const lines = parseLines(text)
  const stray = outsideLines(kind, lines, zoneName)
  const items = kind === 'everything' ? [] : lines
  const ready =
    kind === 'everything' || (lines.length > 0 && stray.length === 0)
  const preview = useMutation({
    mutationFn: () => previewPurge(zoneId, kind, items),
    onSuccess: setPlan,
    onError: (e) => {
      if (isOutsideZone(e) || isInvalidPurge(e))
        setFieldError(cacheErrorMessage(e, t))
      else setError(cacheErrorMessage(e, t))
    },
  })
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(cacheErrorMessage(e, t)),
  )
  const reset = () => {
    setPlan(null)
    setError('')
    setFieldError('')
  }
  const confirmed = !plan?.critical || typed === zoneName
  const apply = () => {
    setError('')
    void stepUp.run(
      async () => {
        try {
          await purge.mutateAsync({ kind, items })
        } catch (e) {
          if (isOutsideZone(e) || isInvalidPurge(e)) {
            setFieldError(cacheErrorMessage(e, t))
            setPlan(null)
            return
          }
          throw e
        }
        toast.add({ type: 'success', title: t('cache.purged') })
        onClose()
      },
      plan?.step_up.required ? plan.step_up.reason : undefined,
    )
  }
  const p = plan?.plan.purge
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>{t('cache.purgeTitle')}</SheetTitle>
          <SheetDescription>
            {t('cache.purgeDesc', { zone: zoneName })}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <ul
            aria-label={t('cache.kindLabel')}
            className="flex flex-wrap gap-1.5"
          >
            {PURGE_KINDS.map((k) => (
              <li key={k}>
                <button
                  type="button"
                  aria-pressed={kind === k}
                  className={chipClass(kind === k)}
                  onClick={() => {
                    setKind(k)
                    setTyped('')
                    reset()
                  }}
                >
                  {t(`cache.kind.${k}`)}
                </button>
              </li>
            ))}
          </ul>
          {kind === 'everything' ? (
            <p className="text-sm text-muted-foreground">
              {t('cache.everythingBody', { zone: zoneName })}
            </p>
          ) : (
            <div className="grid gap-1">
              <label htmlFor={fieldId} className="text-xs font-medium">
                {t(`cache.field.${kind}`)}
              </label>
              <Textarea
                id={fieldId}
                value={text}
                rows={4}
                spellCheck={false}
                placeholder={t(`cache.placeholder.${kind}`, { zone: zoneName })}
                aria-invalid={stray.length > 0 || fieldError !== ''}
                aria-describedby={`${fieldId}-msg`}
                className="font-mono"
                onChange={(e) => {
                  setText(e.target.value)
                  reset()
                }}
              />
              <p
                id={`${fieldId}-msg`}
                role={stray.length > 0 || fieldError ? 'alert' : undefined}
                className={
                  stray.length > 0 || fieldError
                    ? 'text-xs text-destructive'
                    : 'text-xs text-muted-foreground'
                }
              >
                {fieldError ||
                  (stray.length > 0
                    ? t('cache.outside', { zone: zoneName, line: stray[0] })
                    : t('cache.lineCount', { count: lines.length }))}
              </p>
            </div>
          )}
          {p ? (
            <section role="status" className="grid gap-2">
              <h3 className="flex items-center gap-2 text-xs font-medium">
                {t('cache.plan')}
                {plan?.critical ? (
                  <Badge variant="destructive">{t('cache.critical')}</Badge>
                ) : null}
              </h3>
              <p className="text-sm">
                {t('cache.planBody', { count: p.count, batches: p.batches })}
              </p>
              {p.sample.length > 0 ? (
                <ul
                  aria-label={t('cache.sample')}
                  className="grid gap-0.5 text-xs"
                >
                  {p.sample.slice(0, SAMPLE_MAX).map((s) => (
                    <li
                      key={s}
                      className="rounded-md bg-muted/60 px-2 py-1 font-mono break-all"
                    >
                      {s}
                    </li>
                  ))}
                </ul>
              ) : null}
              {plan?.critical ? (
                <div className="grid gap-1">
                  <label htmlFor={confirmId} className="text-xs font-medium">
                    {t('cache.typeZone', { zone: zoneName })}
                  </label>
                  <Input
                    id={confirmId}
                    value={typed}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) => setTyped(e.target.value)}
                  />
                </div>
              ) : null}
            </section>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cache.cancel')}
          </Button>
          {plan ? (
            <Button
              type="button"
              variant="destructive"
              disabled={!confirmed || purge.isPending}
              onClick={apply}
            >
              {t('cache.purgeConfirm')}
            </Button>
          ) : (
            <Button
              type="button"
              disabled={!ready || preview.isPending}
              onClick={() => {
                reset()
                preview.mutate()
              }}
            >
              {preview.isPending ? t('cache.checking') : t('cache.preview')}
            </Button>
          )}
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: b54bbb178de5
