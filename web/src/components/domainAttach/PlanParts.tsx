import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import type { AttachRecord, AttachStep } from '../../queries/domainAttach'

const TONE = {
  done: 'success',
  planned: 'info',
  skipped: 'muted',
  failed: 'destructive',
} as const

export function StepsStrip({ steps }: Readonly<{ steps: AttachStep[] }>) {
  const { t } = useTranslation('domainAttach')
  if (steps.length === 0) return null
  return (
    <ol
      aria-label={t('stepsLabel')}
      className="grid gap-1 rounded-lg bg-muted/60 p-2 text-xs"
    >
      {steps.map((s) => (
        <li key={s.id} className="flex flex-wrap items-center gap-2">
          <Badge variant={TONE[s.status]}>{t(`stepStatus.${s.status}`)}</Badge>
          <span className="font-medium">{t(`step.${s.id}`)}</span>
          {s.detail ? (
            <span className="min-w-0 break-all text-muted-foreground">
              {s.detail}
            </span>
          ) : null}
        </li>
      ))}
    </ol>
  )
}

function CopyValue({ value }: Readonly<{ value: string }>) {
  const { t } = useTranslation('domainAttach')
  const { copied, copy } = useCopyToClipboard()
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      aria-label={t('copy', { value })}
      onClick={() => {
        copy(value)
      }}
    >
      {copied ? (
        <CheckGlassIcon size="1.2em" />
      ) : (
        <CopyGlassIcon size="1.2em" />
      )}
    </Button>
  )
}

export function RecordList({
  records,
  copyable = false,
}: Readonly<{ records: AttachRecord[]; copyable?: boolean }>) {
  const { t } = useTranslation('domainAttach')
  return (
    <ul className="grid gap-1 rounded-lg bg-muted p-2 font-mono text-xs">
      {records.map((r) => (
        <li
          key={`${r.type}-${r.name}-${r.content}`}
          className="flex items-center gap-2"
        >
          <span className="w-12 shrink-0 text-muted-foreground">{r.type}</span>
          <span className="min-w-0 flex-1 break-all">
            {r.name} {'->'} {r.content}
            {r.proxied ? ` (${t('proxiedTag')})` : ''}
          </span>
          {copyable ? <CopyValue value={r.content} /> : null}
        </li>
      ))}
    </ul>
  )
}

// ref: 6950bdc0a430
