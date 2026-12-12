import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CheckLight, type CheckState } from '@/components/kit'
import {
  httpsPreflightQueryOptions,
  type HttpsHint,
  type HttpsStatus,
} from '../queries/httpsStatus'

function dnsState(data?: HttpsStatus, hint?: HttpsHint): CheckState {
  if (hint === 'dns') return 'fail'
  if (data?.dns_ok === undefined) return 'unchecked'
  return data.dns_ok ? 'pass' : 'fail'
}

// A CA failure outranks the self-dial, which can pass behind a firewall.
function portState(
  port: number,
  data?: HttpsStatus,
  hint?: HttpsHint,
): CheckState {
  if (port === 80 && hint === 'unreachable') return 'fail'
  const result = data?.preflight?.find((p) => p.port === port)
  if (!result) return 'unchecked'
  return result.reachable ? 'pass' : 'warn'
}

/** HttpsPreflightLights shows DNS, port 80 and port 443, each with its fix. */
export function HttpsPreflightLights({ hint }: { hint?: HttpsHint }) {
  const { t } = useTranslation('https')
  const { data } = useQuery(httpsPreflightQueryOptions())
  const rows = [
    {
      key: 'dns',
      label: t('preflight.dns'),
      state: dnsState(data, hint),
      fix: t('preflight.dnsFix'),
    },
    ...[80, 443].map((port) => ({
      key: `port-${port}`,
      label: t('preflight.port', { port }),
      state: portState(port, data, hint),
      fix: t('preflight.portFix', { port }),
    })),
  ]
  return (
    <div className="space-y-1.5">
      <ul aria-label={t('preflight.title')} className="space-y-1.5">
        {rows.map((row) => (
          <CheckLight
            key={row.key}
            state={row.state}
            label={row.label}
            stateText={t(`preflight.state.${row.state}`)}
          >
            {row.state === 'warn' || row.state === 'fail' ? row.fix : null}
          </CheckLight>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">{t('preflight.scope')}</p>
    </div>
  )
}

// ref: 3e401ac1ce57
