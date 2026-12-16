import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Skeleton } from '@/components/ui/skeleton'
import { routeErrorMessage } from '../../lib/apiError'
import { useProxyConfig } from '../../queries/proxyConfig'

// Read-only view of the generated Caddy routes and published ports, optionally for one app.
export function ProxyConfigCard({ app = '' }: { app?: string }) {
  const { t } = useTranslation('networkProxy')
  const { data, error, isPending } = useProxyConfig(app)
  const [filter, setFilter] = useState('')

  if (isPending) return <Skeleton className="h-24 w-full" />
  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription>{routeErrorMessage(error)}</AlertDescription>
      </Alert>
    )
  }
  const needle = filter.trim().toLowerCase()
  const routes = data.routes.filter(
    (r) => !needle || `${r.domain} ${r.app}`.toLowerCase().includes(needle),
  )
  const ports = data.ports.filter(
    (p) => !needle || p.app.toLowerCase().includes(needle),
  )

  return (
    <section
      className="space-y-4 rounded-lg border border-border p-4"
      aria-labelledby="proxy-config-title"
    >
      <div className="space-y-1">
        <h2 id="proxy-config-title" className="text-base font-medium">
          {t('config.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('config.description')}
        </p>
      </div>
      {app ? null : (
        <input
          type="search"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder={t('config.filter')}
          aria-label={t('config.filter')}
          className="w-full max-w-xs rounded-md border border-border bg-background px-3 py-1.5 text-sm"
        />
      )}
      <div className="space-y-2">
        <h3 className="text-sm font-medium">{t('config.routes')}</h3>
        {routes.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('config.noRoutes')}
          </p>
        ) : (
          <pre className="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs">
            {routes.map((r) => r.snippet).join('\n\n')}
          </pre>
        )}
      </div>
      <div className="space-y-2">
        <h3 className="text-sm font-medium">{t('config.ports')}</h3>
        {ports.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('config.noPorts')}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="text-muted-foreground">
                <tr>
                  <th className="py-1 pr-4 font-normal">{t('table.app')}</th>
                  <th className="py-1 pr-4 font-normal">{t('config.kind')}</th>
                  <th className="py-1 pr-4 font-normal">
                    {t('config.container')}
                  </th>
                  <th className="py-1 pr-4 font-normal">{t('config.host')}</th>
                  <th className="py-1 pr-4 font-normal">
                    {t('config.protocol')}
                  </th>
                  <th className="py-1 font-normal">{t('config.bind')}</th>
                </tr>
              </thead>
              <tbody className="font-mono">
                {ports.map((p) => (
                  <tr
                    key={`${p.app}:${p.kind}:${p.container_port}:${p.protocol}`}
                  >
                    <td className="py-1 pr-4">{p.app}</td>
                    <td className="py-1 pr-4">{t(`config.kinds.${p.kind}`)}</td>
                    <td className="py-1 pr-4">{p.container_port}</td>
                    <td className="py-1 pr-4">
                      {p.host_port > 0 ? p.host_port : t('config.auto')}
                    </td>
                    <td className="py-1 pr-4">{p.protocol}</td>
                    <td className="py-1">{p.bind}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </section>
  )
}
