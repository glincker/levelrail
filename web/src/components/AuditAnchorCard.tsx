import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ApiError } from '../lib/apiError'
import { downloadText } from '../lib/sqlConsole/export'
import {
  AUDIT_ANCHOR_MAX_BYTES,
  auditAnchorKeyQueryOptions,
  auditAnchorStatusQueryOptions,
  checkAuditAnchors,
  fetchAuditAnchorHead,
  parseAuditAnchors,
  type AuditAnchor,
} from '../queries/auditLog'
import { useTextFilePick } from '../hooks/useTextFilePick'
import { formatDateTime } from '@/lib/formatDate'

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <span className="inline-flex items-baseline gap-1">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-medium tabular-nums">{value}</span>
    </span>
  )
}

type PickedFile =
  | { error: 'tooLarge' | 'unreadable' }
  | { name: string; anchors: AuditAnchor[] }

function AnchorTools() {
  const { t } = useTranslation('auditLog')
  const [picked, setPicked] = useState<PickedFile | null>(null)
  const picker = useTextFilePick()
  const download = useMutation({
    meta: { errorToast: false },
    mutationFn: fetchAuditAnchorHead,
    onSuccess: (head) => {
      downloadText(
        `audit-anchor-${head.seq}.jsonl`,
        'application/x-ndjson',
        `${JSON.stringify(head)}\n`,
      )
    },
  })
  const check = useMutation({
    meta: { errorToast: false },
    mutationFn: checkAuditAnchors,
  })

  async function pick(file: File | undefined) {
    check.reset()
    picker.setError(null)
    if (!file) return setPicked(null)
    if (file.size > AUDIT_ANCHOR_MAX_BYTES) {
      return setPicked({ error: 'tooLarge' })
    }
    const text = await picker.read(file, AUDIT_ANCHOR_MAX_BYTES)
    if (text === null) return setPicked(null)
    const anchors = parseAuditAnchors(text)
    setPicked(anchors ? { name: file.name, anchors } : { error: 'unreadable' })
  }

  const report = check.data
  const failure = download.error ?? check.error

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={download.isPending}
          onClick={() => {
            download.mutate()
          }}
        >
          {t('anchor.download')}
        </Button>
        <label className="flex min-w-0 flex-wrap items-center gap-2">
          <span>{t('anchor.checkFile')}</span>
          <Input
            type="file"
            accept=".json,.jsonl,.ndjson,.txt"
            className="w-auto max-w-full min-w-0"
            onChange={(e) => {
              void pick(e.target.files?.[0])
            }}
          />
        </label>
        {picked && 'anchors' in picked ? (
          <Button
            type="button"
            size="sm"
            disabled={check.isPending}
            onClick={() => {
              check.mutate(picked.anchors)
            }}
          >
            {t('anchor.check', { total: picked.anchors.length })}
          </Button>
        ) : null}
      </div>
      {picked && 'error' in picked ? (
        <p role="alert" className="text-destructive">
          {t(`anchor.${picked.error}`)}
        </p>
      ) : null}
      {picker.error ? (
        <p role="alert" className="text-destructive">
          {picker.error}
        </p>
      ) : null}
      {failure ? (
        <p role="alert" className="text-destructive">
          {failure.message}
        </p>
      ) : null}
      {report ? (
        <Alert variant={report.ok ? 'default' : 'destructive'}>
          {report.ok ? (
            <ShieldCheckGlassIcon size="1.2em" aria-hidden="true" />
          ) : (
            <TriangleAlertGlassIcon size="1.2em" aria-hidden="true" />
          )}
          <AlertTitle>
            {report.ok ? t('anchor.match') : t('anchor.mismatch')}
          </AlertTitle>
          <AlertDescription>
            <p>
              {t('anchor.report', {
                checked: report.checked,
                matched: report.matched,
                compacted: report.compacted,
                unverified: report.unverified,
                head: report.live_head,
              })}
            </p>
            {(report.problems ?? []).map((p) => (
              <p key={`${p.seq}-${p.reason}`}>
                {t('verify.problem', { seq: p.seq, reason: p.reason })}
              </p>
            ))}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

export function AuditAnchorCard() {
  const { t } = useTranslation('auditLog')
  const { data, error, refetch } = useQuery(auditAnchorStatusQueryOptions())
  const { data: key } = useQuery(auditAnchorKeyQueryOptions())

  if (error instanceof ApiError && [403, 404].includes(error.status)) {
    return null
  }
  if (error && !data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data) return null

  return (
    <section
      aria-label={t('anchor.title')}
      className="space-y-2 rounded-lg border bg-card px-3 py-2 text-sm"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <span className="inline-flex items-center gap-1.5 font-medium">
          <ShieldCheckGlassIcon size="1.2em" aria-hidden="true" />
          {t('anchor.title')}
        </span>
        {data.enabled ? (
          <>
            <Badge variant="success">{t('anchor.exporting')}</Badge>
            <span className="text-muted-foreground">
              {data.last_exported_at
                ? `${t('anchor.lastExported', { seq: data.last_exported_seq })} ${t('anchor.at', { time: formatDateTime(new Date(data.last_exported_at)) })}`
                : t('anchor.never')}
            </span>
            <Stat label={t('anchor.exported')} value={data.exported} />
            <Stat label={t('anchor.failed')} value={data.failed} />
            <Stat label={t('anchor.dropped')} value={data.dropped} />
            <Stat label={t('anchor.queued')} value={data.queued} />
          </>
        ) : (
          <>
            <Badge variant="muted">{t('anchor.off')}</Badge>
            <span className="text-muted-foreground">{t('anchor.offHint')}</span>
            <Link
              to="/settings/security-runtime"
              className={buttonVariants({ variant: 'link', size: 'sm' })}
            >
              {t('anchor.offLink')}
            </Link>
          </>
        )}
      </div>
      {key ? (
        <p className="flex flex-wrap items-baseline gap-x-2 text-xs text-muted-foreground">
          <span>{t('anchor.signingKey')}</span>
          <code className="break-all font-mono" title={key.public_key}>
            {key.fingerprint}
          </code>
          <span>{t('anchor.keyId', { id: key.key_id })}</span>
        </p>
      ) : null}
      <AnchorTools />
      {data.enabled && data.last_error ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon size="1.2em" aria-hidden="true" />
          <AlertTitle>{t('anchor.lastError')}</AlertTitle>
          <AlertDescription>
            {data.last_error}
            {data.last_error_at
              ? ` ${t('anchor.at', { time: formatDateTime(new Date(data.last_error_at)) })}`
              : ''}
          </AlertDescription>
        </Alert>
      ) : null}
    </section>
  )
}
