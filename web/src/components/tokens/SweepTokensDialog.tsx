import { useEffect, useId, useState } from 'react'
import { formatDate } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useSweepTokens } from '../../queries/tokenList'
import { TOKEN_SWEEP_DAYS } from '../../lib/tokenListConfig'
import type { SweepResult } from '../../types/tokenList'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Root session only; the server stays the authority and answers 403 otherwise.
export function SweepTokensDialog({ disabled }: { disabled: boolean }) {
  const { t } = useTranslation('tokenList')
  const [open, setOpen] = useState(false)
  const [days, setDays] = useState(String(TOKEN_SWEEP_DAYS))
  const [preview, setPreview] = useState<SweepResult | null>(null)
  const [error, setError] = useState<string | null>(null)
  const sweep = useSweepTokens()
  const run = sweep.mutateAsync
  const id = useId()
  const n = Number(days)
  const valid = days !== '' && Number.isInteger(n) && n >= 1

  // Dry run on open and whenever the window changes, so the list is never stale.
  useEffect(() => {
    if (!open || !valid) return undefined
    let live = true
    const timer = window.setTimeout(() => {
      run({ days: n, dryRun: true })
        .then((res) => {
          if (live) {
            setPreview(res)
            setError(null)
          }
        })
        .catch((err: unknown) => {
          if (live) setError(err instanceof Error ? err.message : '')
        })
    }, 200)
    return () => {
      live = false
      window.clearTimeout(timer)
    }
  }, [open, valid, n, run])

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setPreview(null)
      }}
      size="sm"
      trigger={
        <DialogTrigger
          render={
            <Button
              variant="outline"
              size="sm"
              disabled={disabled}
              title={disabled ? t('sweep.rootOnly') : undefined}
            />
          }
        >
          <BroomGlassIcon aria-hidden="true" />
          {t('sweep.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('sweep.title')}</DialogTitle>
          <DialogDescription>{t('sweep.description')}</DialogDescription>
        </ModalHeader>
        <div className="space-y-1.5">
          <Label htmlFor={id}>{t('sweep.days')}</Label>
          <Input
            id={id}
            type="number"
            min={1}
            value={days}
            onChange={(e) => {
              setDays(e.target.value)
              setPreview(null)
            }}
          />
        </div>
        <p role="status" aria-live="polite" className="text-sm">
          {preview
            ? preview.count > 0
              ? t('sweep.preview', { count: preview.count })
              : t('sweep.nothing')
            : t('sweep.checking')}
        </p>
        {preview && preview.count > 0 ? (
          <ul className="max-h-48 space-y-1 overflow-y-auto text-sm">
            {preview.items.map((item) => (
              <li key={item.id} className="flex justify-between gap-3">
                <TruncatedText
                  as="span"
                  text={item.name}
                  className="truncate"
                />
                <span className="shrink-0 text-muted-foreground">
                  {item.last_used_at
                    ? t('sweep.lastUsed', {
                        when: formatDate(item.last_used_at),
                      })
                    : t('sweep.neverUsed')}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-tone-danger">
            {t('sweep.failed', { message: error })}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            variant="destructive-solid"
            disabled={!preview || preview.count === 0 || sweep.isPending}
            onClick={() => {
              run({ days: n, dryRun: false, confirmCount: preview?.count })
                .then(() => {
                  setOpen(false)
                  setPreview(null)
                })
                .catch((err: unknown) => {
                  setError(err instanceof Error ? err.message : '')
                })
            }}
          >
            {sweep.isPending
              ? t('sweep.pending')
              : t('sweep.confirm', { count: preview?.count ?? 0 })}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 9ded16ece225
