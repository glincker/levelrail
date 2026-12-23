import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { CopyButton } from '@/components/ui/copy-button'
import type { LoggedRoute } from '@/queries/cloudflareTunnel'
import { ServiceUrl } from './ServiceUrl'

/** Each public hostname, where it goes and whether the connector can reach it. */
export function TunnelRoutes({ routes }: Readonly<{ routes: LoggedRoute[] }>) {
  const { t } = useTranslation('cloudflareTunnel')
  if (routes.length === 0) return null
  return (
    <ul className="space-y-2" aria-label={t('routes.title')}>
      {routes.map((r) => (
        <li
          key={`${r.hostname}${r.path ?? ''}`}
          className="space-y-1.5 rounded-lg border border-border p-3"
        >
          <div className="flex flex-wrap items-center gap-2">
            {r.error ? (
              <CircleAlertGlassIcon className="size-4 text-tone-warning" />
            ) : (
              <CircleCheckGlassIcon className="size-4 text-tone-success" />
            )}
            <a
              href={`https://${r.hostname}${r.path ?? ''}`}
              target="_blank"
              rel="noreferrer"
              className="font-mono text-sm font-medium break-all text-foreground underline underline-offset-4"
            >
              {r.hostname}
              {r.path}
            </a>
            <CopyButton
              value={`https://${r.hostname}${r.path ?? ''}`}
              aria-label={t('copyUrl', { url: r.hostname })}
            />
          </div>
          <p className="font-mono text-xs break-all text-muted-foreground">
            {r.service}
          </p>
          {r.error ? (
            <>
              <p className="text-sm text-tone-warning">
                {t(`routes.error.${r.error}`)}
              </p>
              {r.suggested && r.suggested !== r.service ? (
                <ServiceUrl url={r.suggested} label={t('routes.use')} />
              ) : null}
            </>
          ) : null}
          {r.warnings?.map((w) => (
            <p key={w} className="text-xs text-tone-warning">
              {t(`routes.warning.${w}`)}
            </p>
          ))}
        </li>
      ))}
    </ul>
  )
}
