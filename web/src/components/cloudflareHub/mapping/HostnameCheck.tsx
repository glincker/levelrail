import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { httpsCheckQueryOptions } from '../../../queries/httpsCheck'
import { StatusPill, type Tone } from '../overview/overviewTone'

const TONE: Record<'ok' | 'warn' | 'error', Tone> = {
  ok: 'success',
  warn: 'warning',
  error: 'danger',
}

// Runs only when asked: the check dials the hostname from the server.
export function HostnameCheck({
  hostname,
  app = '',
}: Readonly<{ hostname: string; app?: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const [asked, setAsked] = useState(false)
  const q = useQuery({
    ...httpsCheckQueryOptions(hostname),
    enabled: asked,
  })
  const problems = (q.data?.findings ?? []).filter((f) => f.severity !== 'ok')
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        disabled={q.isFetching}
        aria-label={t('check.label', { hostname })}
        onClick={() => (asked ? void q.refetch() : setAsked(true))}
      >
        {q.isFetching ? t('check.running') : t('check.run')}
      </Button>
      <div role="status" className="w-full empty:hidden">
        {q.isError ? (
          <p className="text-xs text-muted-foreground">{q.error.message}</p>
        ) : q.data ? (
          <div className="grid gap-1 rounded-lg border border-border bg-card p-2 font-sans text-xs">
            <StatusPill tone={TONE[q.data.status]}>
              {t(`check.status.${q.data.status}`)}
            </StatusPill>
            {problems.map((f) => (
              <p key={f.id}>
                <span className="font-medium">{f.title}</span>{' '}
                <span className="text-muted-foreground">{f.message}</span>
              </p>
            ))}
            {problems.length > 0 ? (
              <Link
                to="/domains/$domain"
                params={{ domain: hostname }}
                search={{ app }}
                className="w-fit font-medium underline underline-offset-2"
              >
                {t('check.fix')}
              </Link>
            ) : null}
          </div>
        ) : null}
      </div>
    </>
  )
}

// ref: 7614702ce15b
