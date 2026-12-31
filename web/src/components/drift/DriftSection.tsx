import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  driftQueryOptions,
  useFixDrift,
  type DriftFinding,
} from '@/queries/drift'

function DriftRow({ finding }: { finding: DriftFinding }) {
  const { t } = useTranslation('drift')
  const fix = useFixDrift()
  const action = finding.class === 'route' ? 'syncRoutes' : 'apply'

  return (
    <li className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card p-3">
      <div className="flex min-w-0 flex-1 items-start gap-2.5">
        <TriangleAlertGlassIcon
          className="size-6 shrink-0 text-tone-warning"
          aria-hidden="true"
        />
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium break-words">{finding.resource}</p>
          <p className="text-xs break-words text-muted-foreground">
            {t(`reason.${finding.reason}`)}
            {finding.keys?.length ? ` (${finding.keys.join(', ')})` : ''}
          </p>
          {finding.detail ? (
            <p className="text-xs break-words text-muted-foreground">
              {finding.detail}
            </p>
          ) : null}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {finding.app ? (
          <Button
            size="sm"
            variant="outline"
            aria-label={t('openApp', { name: finding.app })}
            render={<Link to="/apps/$name" params={{ name: finding.app }} />}
          >
            {t('open')}
          </Button>
        ) : null}
        {finding.fix ? (
          <ConfirmAction
            trigger={(open) => (
              <Button size="sm" onClick={open}>
                {t(`${action}.label`)}
              </Button>
            )}
            title={t(`${action}.title`, { name: finding.resource })}
            consequences={[t(`${action}.consequence`)]}
            confirmLabel={t(`${action}.label`)}
            pending={fix.isPending}
            error={fix.error?.message}
            onOpenChange={() => {
              fix.reset()
            }}
            onConfirm={(close) => {
              if (finding.fix) fix.mutate(finding.fix, { onSuccess: close })
            }}
          />
        ) : null}
      </div>
    </li>
  )
}

// Stays out of the page when nothing differs.
export function DriftSection() {
  const { t } = useTranslation('drift')
  const query = useQuery(driftQueryOptions)

  if (query.isError) {
    return (
      <LoadError
        title={t('loadFailed')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }
  const findings = query.data?.findings ?? []
  if (findings.length === 0) return null

  return (
    <section aria-labelledby="drift-title" className="space-y-2">
      <h2 id="drift-title" className="text-sm font-semibold">
        {t('title')}
      </h2>
      <ul className="space-y-2">
        {findings.map((f) => (
          <DriftRow key={f.id} finding={f} />
        ))}
      </ul>
    </section>
  )
}

// ref: 2541072a5b39
