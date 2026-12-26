import { useTranslation } from 'react-i18next'
import type { EditDomainsResult } from '../../queries/appEnvironmentDomains'

// What a domain save did beyond the list itself: DNS, env and port follow ups.
export function DomainSaveReport({ result }: { result: EditDomainsResult }) {
  const { t } = useTranslation('domains')
  const lines: string[] = []
  for (const r of result.dns_results ?? []) {
    const state = r.message ? `${r.dns}, ${r.message}` : r.dns
    lines.push(`${r.domain} · ${t('editor.saveReport.dns', { state })}`)
  }
  for (const { domain, dns, port } of result.hints ?? []) {
    if (
      dns?.record &&
      (dns.status === 'missing' || dns.status === 'mismatch')
    ) {
      lines.push(t('editor.saveReport.dnsRecord', { domain, ...dns.record }))
    }
    if (port && !port.matches && port.saved > 0) {
      lines.push(
        t('editor.saveReport.port', {
          domain,
          port: port.port,
          saved: port.saved,
        }),
      )
    }
  }
  if (result.env_skipped?.length) {
    lines.push(
      t('editor.saveReport.envSkipped', {
        names: result.env_skipped.join(', '),
      }),
    )
  }
  if (result.env_skipped_hidden) {
    lines.push(
      t('editor.saveReport.envHidden', { count: result.env_skipped_hidden }),
    )
  }
  if (lines.length === 0) return null
  return (
    <ul role="status" className="space-y-1 text-sm text-muted-foreground">
      {lines.map((line) => (
        <li key={line} className="break-words">
          {line}
        </li>
      ))}
    </ul>
  )
}

// ref: 7fa5483cd4cc
