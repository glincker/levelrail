import { formatDateTime } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import {
  useRedeliverAttempt,
  useWebhookAttempts,
  type WebhookAttempt,
  type WebhookAttemptKind,
} from '../../queries/webhookAttempts'

const GONE = 410

function outcome(a: WebhookAttempt): 'ok' | 'failed' | 'error' {
  if (a.error) return 'error'
  return a.status_code >= 200 && a.status_code < 300 ? 'ok' : 'failed'
}

const OUTCOME_VARIANT = {
  ok: 'success',
  failed: 'warning',
  error: 'destructive',
} as const

const OUTCOME_KEYS = {
  ok: 'outcome.ok',
  failed: 'outcome.failed',
  error: 'outcome.error',
} as const

// Attempt log for one event or bucket webhook; root only, as the API is.
export function WebhookAttempts({
  kind,
  targetId,
}: Readonly<{ kind: WebhookAttemptKind; targetId: string }>) {
  const { t } = useTranslation('webhookAttempts')
  const isRoot = useIsRoot()
  const q = useWebhookAttempts(targetId, isRoot)
  const redeliver = useRedeliverAttempt(targetId)
  if (!isRoot) return null

  const send = (id: string) =>
    redeliver.mutate(id, {
      onSuccess: () => toast.add({ type: 'success', title: t('queued') }),
      onError: (e) =>
        toast.add({
          type: 'error',
          title:
            e instanceof ApiError && e.status === GONE
              ? t('gone')
              : t('redeliverFailed', { message: e.message }),
        }),
    })

  if (q.isPending) {
    return <p className="text-xs text-muted-foreground">{t('loading')}</p>
  }
  if (q.isError) {
    return (
      <p role="alert" className="text-xs text-destructive">
        {q.error.message}
      </p>
    )
  }
  const rows = q.data.filter((a) => a.kind === kind)
  if (rows.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('empty')}</p>
  }
  return (
    <section aria-label={t('title')} className="grid gap-1.5">
      <h4 className="text-xs font-medium text-muted-foreground">
        {t('title')}
      </h4>
      <ul className="grid gap-1">
        {rows.map((a) => {
          const o = outcome(a)
          return (
            <li
              key={a.id}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md bg-muted/40 px-3 py-1.5 text-xs"
            >
              <Badge variant={OUTCOME_VARIANT[o]}>{t(OUTCOME_KEYS[o])}</Badge>
              <code className="font-mono">{a.event}</code>
              <span className="text-muted-foreground">
                {t('attempt', { count: a.attempt })}
              </span>
              {a.status_code > 0 ? (
                <span className="font-mono">{a.status_code}</span>
              ) : null}
              <span className="tabular-nums text-muted-foreground">
                {t('duration', { ms: a.duration_ms })}
              </span>
              <span className="text-muted-foreground">
                {formatDateTime(a.created_at)}
              </span>
              {a.error ? (
                <span className="min-w-0 break-words text-destructive">
                  {a.error}
                </span>
              ) : null}
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="ml-auto"
                disabled={redeliver.isPending}
                onClick={() => send(a.id)}
              >
                <RotateCwGlassIcon className="size-4" aria-hidden="true" />
                {t('redeliver')}
              </Button>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

// ref: c8d79a427598
