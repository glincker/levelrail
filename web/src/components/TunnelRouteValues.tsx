import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import type { DnsTunnelRoute } from '../queries/dnsProvider'

/** TunnelRouteValues lists what to type into a Cloudflare tunnel public hostname. */
export function TunnelRouteValues({ route }: { route: DnsTunnelRoute }) {
  const { t } = useTranslation('https')
  const rows = [
    ['publicHostname', route.public_hostname],
    ['service', route.service],
    ['hostHeader', route.http_host_header],
    ['originServerName', route.origin_server_name],
  ] as const
  return (
    <div className="mt-2 space-y-2">
      <p className="text-xs">
        {route.enabled
          ? t('dnsProvider.tunnel.enabled')
          : t('dnsProvider.tunnel.disabled')}
      </p>
      {rows.map(([key, value]) => (
        <div key={key} className="space-y-1">
          <p className="text-xs font-medium">
            {t(`dnsProvider.tunnel.${key}`)}
          </p>
          <CommandBlock code={value} label={t(`dnsProvider.tunnel.${key}`)} />
        </div>
      ))}
      {route.warnings?.includes('wildcard_depth') ? (
        <p className="text-xs text-tone-warning">
          {t('dnsProvider.tunnel.wildcardDepth')}
        </p>
      ) : null}
    </div>
  )
}
