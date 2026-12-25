import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import type { ErrorCause } from '../../queries/errorsFleet'
import { SuspectRollback } from '../errorTracking/SuspectRollback'

// Keeps an opened cause short enough to render without virtualizing.
const ROWS_SHOWN = 50

export function ErrorCauseCard({
  cause,
  canWrite,
  onChange,
}: {
  cause: ErrorCause
  canWrite: boolean
  onChange: (to: 'resolved' | 'ignored') => void
}) {
  const { t } = useTranslation('errorsFleet')
  const [open, setOpen] = useState(false)
  const name = cause.subject ?? ''
  const resolvable = cause.issues.filter((i) => i.status !== 'resolved').length
  const ignorable = cause.issues.filter((i) => i.status !== 'ignored').length

  return (
    <Card>
      <CardHeader className="gap-1">
        <CardTitle className="text-base">
          {t(`causes.reason.${cause.kind}`, { name })}
        </CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('causes.counts', {
            errors: cause.issues.length,
            events: cause.events,
            apps: cause.apps.join(', '),
          })}
        </p>
        <p className="text-xs text-muted-foreground">
          {t('causes.began', {
            from: formatDateTime(new Date(cause.since_ns / 1_000_000)),
            to: formatDateTime(new Date(cause.until_ns / 1_000_000)),
          })}
        </p>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          {cause.subject_kind === 'database' && name ? (
            <Button
              size="sm"
              variant="outline"
              render={<Link to="/databases/$name" params={{ name }} />}
              nativeButton={false}
            >
              {t('causes.openDatabase', { name })}
            </Button>
          ) : null}
          {cause.subject_kind === 'app' && name ? (
            <Button
              size="sm"
              variant="outline"
              render={<Link to="/apps/$name/errors" params={{ name }} />}
              nativeButton={false}
            >
              {t('causes.openApp', { name })}
            </Button>
          ) : null}
          {cause.rollback ? (
            <SuspectRollback
              app={cause.rollback.app}
              previousId={cause.rollback.previous_id}
              label={cause.rollback.previous_label}
            />
          ) : null}
          {canWrite && resolvable > 0 ? (
            <Button
              type="button"
              size="sm"
              writeAction
              onClick={() => onChange('resolved')}
            >
              {t('causes.resolve', { count: resolvable })}
            </Button>
          ) : null}
          {canWrite && ignorable > 0 ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              writeAction
              onClick={() => onChange('ignored')}
            >
              {t('causes.ignore')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-expanded={open}
            onClick={() => setOpen((v) => !v)}
          >
            {open ? t('causes.hide') : t('causes.show')}
          </Button>
        </div>
        {open ? (
          <ul className="divide-y divide-border text-sm">
            {cause.issues.slice(0, ROWS_SHOWN).map((i) => (
              <li key={`${i.app}/${i.fingerprint}`} className="min-w-0 py-2">
                <TruncatedText text={i.title} />
                <Link
                  to="/apps/$name/errors"
                  params={{ name: i.app }}
                  search={{ issue: i.fingerprint }}
                  className="text-xs text-muted-foreground underline"
                >
                  {i.app}
                </Link>
              </li>
            ))}
          </ul>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: db73fecbc510
