import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { Summary } from '@/components/ui/summary'
import { formatSize } from '../../lib/format'
import { usePageCheck, useRunPageCheck } from '../../queries/deployChanges'
import { RelativeTime } from '../kit'

/** What the start page check found. A warning only, never a deploy status. */
export function PageCheckCard({
  appName,
  deployId,
  canRun,
}: Readonly<{ appName: string; deployId: string; canRun: boolean }>) {
  const { t } = useTranslation('deployChanges')
  const { data, error } = usePageCheck(appName, deployId)
  const run = useRunPageCheck(appName)
  if (error)
    return (
      <p className="text-xs wrap-anywhere text-muted-foreground">
        {t('page.title')}: {error.message}
      </p>
    )
  if (!data || (data.state === 'none' && !canRun)) return null
  // An unreachable run is not stored, so show what the run itself answered.
  const shown =
    run.data?.deploy_id === deployId && run.data.state === 'unreachable'
      ? run.data
      : data
  const page = shown.page
  const insecure = page?.insecure ?? []
  const assets = page?.assets ?? []
  return (
    <section
      aria-label={t('page.title')}
      className="space-y-2 rounded-lg border border-border px-3 py-2"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {t('page.title')}
        </h3>
        {shown.checked_at ? (
          <span className="text-xs text-muted-foreground">
            <RelativeTime at={shown.checked_at} />
          </span>
        ) : null}
        {canRun ? (
          <div className="ml-auto">
            <RoleGate ability="deploy">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={run.isPending}
                onClick={() => {
                  run.mutate()
                }}
              >
                {run.isPending ? t('page.running') : t('page.run')}
              </Button>
            </RoleGate>
          </div>
        ) : null}
      </div>
      {shown.state !== 'checked' || !page ? (
        <p className="text-sm wrap-anywhere text-muted-foreground">
          {t(`page.state.${shown.state === 'checked' ? 'none' : shown.state}`)}
          {page?.message ? ` ${page.message}` : null}
        </p>
      ) : (
        <>
          {page.insecure_count > 0 ? (
            <div className="space-y-1">
              <p className="flex items-center gap-1.5 text-sm font-medium">
                <TriangleAlertGlassIcon
                  aria-hidden="true"
                  className="size-4 text-tone-warning"
                />
                {t('page.insecure', { value: page.insecure_count })}
              </p>
              <ul className="text-xs">
                {insecure.map((i) => (
                  <li key={`${i.kind}:${i.url}`} className="break-all">
                    <span className="text-muted-foreground">{i.kind}</span>{' '}
                    <span className="font-mono">{i.url}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          <p className="text-sm text-muted-foreground">
            {t('page.size', {
              total: formatSize(page.total_bytes),
              html: formatSize(page.html_bytes),
            })}
          </p>
          {page.external_not_measured > 0 ||
          page.skipped > 0 ||
          page.truncated ? (
            <p className="text-xs text-muted-foreground">
              {t('page.partial', {
                external: page.external_not_measured,
                skipped: page.skipped,
              })}
            </p>
          ) : null}
          {assets.length > 0 ? (
            <details>
              <Summary className="text-xs font-medium">
                {t('page.files', { value: assets.length })}
              </Summary>
              <ul className="pt-1 text-xs">
                {assets.map((a, i) => (
                  <li
                    key={`${i}:${a.kind}:${a.path}`}
                    className="flex justify-between gap-3"
                  >
                    <span className="font-mono break-all">{a.path}</span>
                    <span className="shrink-0 text-muted-foreground tabular-nums">
                      {a.measured ? formatSize(a.bytes) : t('page.notMeasured')}
                      {a.truncated ? '+' : null}
                    </span>
                  </li>
                ))}
              </ul>
            </details>
          ) : null}
        </>
      )}
      {run.isError ? (
        <p role="alert" className="text-sm wrap-anywhere text-tone-danger">
          {run.error.message}
        </p>
      ) : null}
    </section>
  )
}

// ref: 078df775fddb
