import { useState, type ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

// Preview a host change, show what it does, then apply it on a second click.
export function PreviewApply<P, R = P>({
  openLabel,
  applyLabel,
  load,
  describe,
  canApply,
  apply,
  done,
  confirmWord,
}: {
  openLabel: string
  applyLabel: string
  load: () => Promise<P>
  describe: (plan: P) => ReactNode
  canApply: (plan: P) => boolean
  apply: (plan: P) => Promise<R>
  done: (result: R) => ReactNode
  confirmWord?: string
}) {
  const { t } = useTranslation('hostFixes')
  const [typed, setTyped] = useState('')
  const preview = useMutation({ mutationFn: load })
  const run = useMutation({ mutationFn: apply })
  const plan = preview.data
  return (
    <div className="space-y-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={preview.isPending}
        onClick={() => {
          run.reset()
          preview.mutate()
        }}
      >
        {preview.isPending ? t('checking') : openLabel}
      </Button>
      {preview.error ? <ApiErrorAlert error={preview.error} /> : null}
      {plan !== undefined && run.data === undefined ? (
        <div className="space-y-2 text-sm">
          {describe(plan)}
          {canApply(plan) ? (
            <div className="flex flex-wrap items-center gap-2">
              {confirmWord ? (
                <Input
                  className="w-40"
                  aria-label={t('typeToConfirm', { word: confirmWord })}
                  placeholder={t('typeToConfirm', { word: confirmWord })}
                  value={typed}
                  onChange={(e) => setTyped(e.target.value)}
                />
              ) : null}
              <Button
                type="button"
                size="sm"
                disabled={
                  run.isPending || (!!confirmWord && typed !== confirmWord)
                }
                onClick={() => run.mutate(plan)}
              >
                {run.isPending ? t('working') : applyLabel}
              </Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {run.error ? <ApiErrorAlert error={run.error} /> : null}
      {run.data !== undefined ? (
        <div className="space-y-2 text-sm">{done(run.data)}</div>
      ) : null}
    </div>
  )
}

// ref: c5366d98d4e1
