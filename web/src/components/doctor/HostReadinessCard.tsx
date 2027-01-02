import { ServerGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { Badge } from '@/components/ui/badge'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useHostReadiness } from '../../queries/hostReadiness'

const BADGE = { ok: 'success', warn: 'warning', unknown: 'outline' } as const

// Host kernel, clock and OS support checks; root only, like the route behind it.
export function HostReadinessCard() {
  const t = useUntypedNamespaceT('hostReadiness')
  const isRoot = useIsRoot()
  const { data, error, refetch } = useHostReadiness(isRoot)
  const results = Array.isArray(data?.results) ? data.results : []
  const rows = results.flatMap((r) =>
    r.status === 'not_applicable' ? [] : [{ ...r, status: r.status }],
  )
  if (isRoot && error && !data) {
    return (
      <LoadError
        title={t('title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!isRoot || rows.length === 0) return null
  const warnings = rows.filter((r) => r.status === 'warn').length

  return (
    <SettingsSection
      id="host-readiness"
      icon={<ServerGlassIcon className="size-5" />}
      title={t('title')}
      info={t('description')}
      summary={t('summary', { warnings, total: rows.length })}
      attention={
        warnings > 0
          ? { label: t('attention', { count: warnings }) }
          : undefined
      }
    >
      <ul className="divide-y divide-border/50">
        {rows.map((r) => (
          <li key={r.check} className="flex flex-col gap-1 px-4 py-2 text-sm">
            <span className="flex items-center gap-2">
              <Badge variant={BADGE[r.status]}>{t(`status.${r.status}`)}</Badge>
              <span className="min-w-0 break-all font-mono">{r.check}</span>
            </span>
            <span className="text-muted-foreground">{r.message}</span>
            {r.status !== 'ok' && r.fix ? <span>{r.fix}</span> : null}
          </li>
        ))}
      </ul>
    </SettingsSection>
  )
}

// ref: b9762dbe08c8
