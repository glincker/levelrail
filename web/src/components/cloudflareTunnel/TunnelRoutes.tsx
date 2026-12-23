import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
} from '@thesvg/ui-react'
import { CopyButton } from '@/components/ui/copy-button'
import type { LoggedRoute } from '@/queries/cloudflareTunnel'
import { ServiceUrl } from './ServiceUrl'

/** Each public hostname, where it goes and whether the connector can reach it. */
export function TunnelRoutes({ routes }: Readonly<{ routes: LoggedRoute[] }>) {
  const { t } = useTranslation('cloudflareTunnel')
  if (routes.length === 0) return null
  return (
    <ul className="divide-y divide-border" aria-label={t('routes.title')}>
      {routes.map((r) => (
        <li
          key={`${r.hostname}${r.path ?? ''}`}
          className="flex gap-3 py-3 first:pt-0"
        >
          {r.error ? (
            <CircleAlertGlassIcon
              aria-hidden="true"
              className="mt-1 size-5 shrink-0 text-tone-warning"
            />
          ) : (
            <CircleCheckGlassIcon
              aria-hidden="true"
              className="mt-1 size-5 shrink-0 text-tone-success"
            />
          )}
          <div className="min-w-0 flex-1 space-y-1.5">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span className="inline-flex min-w-0 items-center gap-1.5">
                <a
                  href={`https://${r.hostname}${r.path ?? ''}`}
                  target="_blank"
                  rel="noreferrer"
                  className="text-base font-medium break-all text-foreground underline-offset-4 hover:underline"
                >
                  {r.hostname}
                  {r.path}
                </a>
                <CopyButton
                  value={`https://${r.hostname}${r.path ?? ''}`}
                  aria-label={t('copyUrl', { url: r.hostname })}
                />
              </span>
              <span className="inline-flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
                <ArrowRightGlassIcon
                  aria-hidden="true"
                  className="size-4 shrink-0"
                />
                <span className="font-mono break-all">{r.service}</span>
              </span>
            </div>
            {r.error ? (
              <p className="text-sm text-tone-warning">
                {t(`routes.error.${r.error}`)}
              </p>
            ) : null}
            {r.error && r.suggested && r.suggested !== r.service ? (
              <ServiceUrl url={r.suggested} label={t('routes.use')} />
            ) : null}
            {r.warnings?.map((w) => (
              <p key={w} className="text-sm text-tone-warning">
                {t(`routes.warning.${w}`)}
              </p>
            ))}
          </div>
        </li>
      ))}
    </ul>
  )
}
