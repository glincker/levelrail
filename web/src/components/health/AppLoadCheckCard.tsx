import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { ApiError, isHiddenLoadError } from '@/lib/apiError'
import {
  useCancelLoadCheck,
  useLoadCheck,
  useStartLoadCheck,
  type LoadCheck,
} from '../../queries/appLoadCheck'

/** A short, capped burst of real requests against one of the app's own domains. */
export function AppLoadCheckCard({
  appName,
  domains,
}: Readonly<{ appName: string; domains: string[] }>) {
  const { t } = useTranslation('loadCheck')
  const { can } = useAbilities()
  const query = useLoadCheck(appName)
  const start = useStartLoadCheck(appName)
  const cancel = useCancelLoadCheck(appName)
  const usable = domains.filter((d) => d && !d.includes('*'))
  const [picked, setPicked] = useState('')
  const [asking, setAsking] = useState(false)
  const domain = usable.includes(picked) ? picked : (usable[0] ?? '')
  const data = query.data
  const needsConfirm =
    start.error instanceof ApiError && start.error.code === 'confirm_required'

  if (isHiddenLoadError(query.error)) return null

  const openChange = (next: boolean) => {
    start.reset()
    setAsking(next)
  }

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center gap-2">
        <CardTitle className="text-base">{t('title')}</CardTitle>
        <span className="text-sm text-muted-foreground">
          {t('description')}
        </span>
      </CardHeader>
      <CardContent className="space-y-3">
        {query.isPending ? <Skeleton className="h-8 w-full" /> : null}
        {query.error ? (
          <p role="alert" className="text-sm text-destructive">
            {query.error.message}
          </p>
        ) : null}
        {data ? (
          <p className="text-xs text-muted-foreground">
            {t('caps', {
              rate: data.rate_per_second,
              concurrency: data.concurrency,
              seconds: data.duration_seconds,
            })}
          </p>
        ) : null}
        {data?.state === 'none' ? (
          <p className="text-sm text-muted-foreground">{t('none')}</p>
        ) : null}
        {data?.state === 'running' ? (
          <Running
            check={data}
            now={query.dataUpdatedAt}
            canCancel={can('write')}
            cancelling={cancel.isPending}
            onCancel={() => cancel.mutate()}
          />
        ) : null}
        {data?.state === 'finished' && data.result ? (
          <Outcome check={data} />
        ) : null}
        {cancel.error ? (
          <p role="alert" className="text-sm text-destructive">
            {cancel.error.message}
          </p>
        ) : null}
        {data && data.state !== 'running' && can('write') ? (
          domain ? (
            <div className="flex flex-wrap items-center gap-2">
              {usable.length > 1 ? (
                <NativeSelect
                  aria-label={t('domain')}
                  value={domain}
                  onChange={(e) => setPicked(e.target.value)}
                >
                  {usable.map((d) => (
                    <option key={d} value={d}>
                      {d}
                    </option>
                  ))}
                </NativeSelect>
              ) : null}
              <Button type="button" size="sm" onClick={() => openChange(true)}>
                {t('run')}
              </Button>
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">{t('noDomain')}</p>
          )
        ) : null}
      </CardContent>
      {data ? (
        <ConfirmDialog
          open={asking}
          onOpenChange={openChange}
          title={t('confirm.title', { domain })}
          consequences={[
            t('confirm.traffic', { domain }),
            t('confirm.limits', {
              rate: data.rate_per_second,
              concurrency: data.concurrency,
              seconds: data.duration_seconds,
            }),
          ]}
          confirmLabel={needsConfirm ? t('confirm.anyway') : t('confirm.start')}
          pendingLabel={t('confirm.starting')}
          pending={start.isPending}
          error={start.error?.message ?? null}
          focusCancel
          onConfirm={() => {
            start.mutate(
              { domain, confirm: needsConfirm },
              { onSuccess: () => setAsking(false) },
            )
          }}
        />
      ) : null}
    </Card>
  )
}

function Running({
  check,
  now,
  canCancel,
  cancelling,
  onCancel,
}: Readonly<{
  check: LoadCheck
  now: number
  canCancel: boolean
  cancelling: boolean
  onCancel: () => void
}>) {
  const { t } = useTranslation('loadCheck')
  const started = check.started_at ? Date.parse(check.started_at) : now
  const total = check.duration_seconds
  const elapsed = Math.min(
    total,
    Math.max(0, Math.round((now - started) / 1000)),
  )
  return (
    <div className="space-y-2">
      <p role="status" className="text-sm break-all">
        {t('running', { url: check.url ?? '' })}
      </p>
      <Progress
        value={total > 0 ? (elapsed / total) * 100 : 0}
        aria-label={t('progress')}
      />
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('elapsed', { elapsed, total })}
        </span>
        {canCancel ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="ml-auto"
            disabled={cancelling}
            onClick={onCancel}
          >
            {t('cancel')}
          </Button>
        ) : null}
      </div>
    </div>
  )
}

function Outcome({ check }: Readonly<{ check: LoadCheck }>) {
  const { t } = useTranslation('loadCheck')
  const result = check.result
  if (!result) return null
  const timings = [
    ['median', result.p50_ms],
    ['p95', result.p95_ms],
    ['slowest', result.max_ms],
  ] as const
  return (
    <div className="space-y-2">
      <p
        role="status"
        className={
          result.reason === 'completed'
            ? 'text-sm font-medium'
            : 'text-sm font-medium text-destructive'
        }
      >
        {result.sentence}
      </p>
      <dl className="flex flex-wrap gap-x-6 gap-y-2">
        {timings.map(([key, ms]) => (
          <div key={key}>
            <dt className="text-xs text-muted-foreground">{t(key)}</dt>
            <dd className="text-sm font-semibold tabular-nums">
              {t('ms', { value: Math.round(ms) })}
            </dd>
          </div>
        ))}
      </dl>
      <p className="text-xs break-all text-muted-foreground">{check.url}</p>
    </div>
  )
}

// ref: a168590debf8
