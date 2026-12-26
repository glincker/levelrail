import { useQuery } from '@tanstack/react-query'
import { formatDate, formatDateTime } from '@/lib/formatDate'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import { ctWatchQueryOptions, useRunCTWatch } from '../../queries/ctWatch'

export function CTWatchCard({ canRun = true }: { canRun?: boolean }) {
  const { t } = useTranslation('certBudget')
  const q = useQuery(ctWatchQueryOptions())
  const tf = useActionFeedbackT()
  const run = useRunCTWatch()
  const s = q.data

  return (
    <section
      aria-label={t('ctWatch.title')}
      className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-border bg-card px-4 py-3"
    >
      <h2 className="flex items-center gap-2 text-sm font-semibold">
        <ShieldCheckGlassIcon size="1.1em" className="text-tone-info" />
        {t('ctWatch.title')}
      </h2>
      {q.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          …
        </p>
      ) : q.isError || !s ? (
        <div className="basis-full">
          <LoadError
            title={t('ctWatch.loadError')}
            error={q.error}
            onRetry={() => {
              void q.refetch()
            }}
          />
        </div>
      ) : (
        <>
          <Badge variant={s.enabled ? 'success' : 'muted'}>
            {s.enabled ? t('ctWatch.on') : t('ctWatch.off')}
          </Badge>
          <p className="text-sm text-muted-foreground">
            {s.enabled
              ? s.last_run
                ? t('ctWatch.lastRun', {
                    when: formatDateTime(s.last_run),
                    n: s.checked,
                  })
                : t('ctWatch.neverRun')
              : t('ctWatch.offHelp')}
          </p>
          {s.last_error ? (
            <p role="alert" className="basis-full text-xs text-tone-danger">
              {t('ctWatch.lastError', { error: s.last_error })}
            </p>
          ) : null}
          {run.isError ? (
            <p role="alert" className="basis-full text-xs text-tone-danger">
              {t('ctWatch.lastError', { error: run.error.message })}
            </p>
          ) : null}
          <div className="ml-auto flex flex-wrap items-center gap-x-4 gap-y-2">
            {s.enabled && canRun ? (
              <Button
                size="sm"
                variant="outline"
                disabled={run.isPending}
                onClick={() => {
                  void run.mutateAsync().then(
                    () =>
                      toast.add({ title: tf('ctRunDone'), type: 'success' }),
                    () => {},
                  )
                }}
              >
                {run.isPending ? t('ctWatch.running') : t('ctWatch.run')}
              </Button>
            ) : null}
            <Link
              to="/settings/security-runtime"
              className="text-sm text-brand underline-offset-4 hover:underline"
            >
              {t('ctWatch.settings')}
            </Link>
          </div>
          {s.enabled && s.last_run && s.findings.length === 0 ? (
            <p className="basis-full text-xs text-muted-foreground">
              {t('ctWatch.none')}
            </p>
          ) : null}
          {s.findings.length > 0 ? (
            <ul className="basis-full divide-y divide-border text-sm">
              {s.findings.map((f) => (
                <li
                  key={`${f.domain}-${f.serial}`}
                  className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5"
                >
                  <Badge variant="warning">{t('ctWatch.unknown')}</Badge>
                  <span className="font-medium">{f.domain}</span>
                  <span className="text-xs text-muted-foreground">
                    {t('ctWatch.detail', {
                      issuer: f.issuer ?? '',
                      serial: f.serial,
                      date: formatDate(f.not_before),
                    })}
                  </span>
                </li>
              ))}
            </ul>
          ) : null}
        </>
      )}
    </section>
  )
}

// ref: f47a106b8b59
