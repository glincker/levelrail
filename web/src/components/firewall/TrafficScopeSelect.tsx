import { useTranslation } from 'react-i18next'
import { NativeSelect } from '@/components/ui/native-select'
import {
  useFirewallBreakdown,
  type FwSelection,
  type FwSource,
} from '../../queries/firewallEdge'
import { parseSelection, selectionValue } from './trafficScope'

/** TrafficScopeSelect picks whose traffic the view counts: every app, one app, one of its domains, or Levelrail itself. */
export function TrafficScopeSelect({
  value,
  onChange,
}: {
  value: FwSelection
  onChange: (next: FwSelection) => void
}) {
  const { t } = useTranslation('firewall')
  const { data } = useFirewallBreakdown('24h')
  const current = selectionValue(value)
  const sources: { id: FwSource; label: string }[] = [
    { id: 'apps', label: t('scope.allApps') },
    ...(data?.limited
      ? []
      : ([
          { id: 'platform', label: t('scope.platform') },
          { id: 'other', label: t('scope.other') },
          { id: 'all', label: t('scope.everything') },
        ] satisfies { id: FwSource; label: string }[])),
  ]
  const groups = [
    ...(data?.apps ?? []).map((a) => ({
      app: a.app ?? '',
      label: a.app ?? '',
      domains: a.domains.map((d) => d.domain),
    })),
    ...[
      { label: t('scope.otherDomains'), group: data?.other_domains },
      { label: t('scope.platform'), group: data?.platform },
    ].flatMap(({ label, group }) =>
      group
        ? [{ app: '', label, domains: group.domains.map((d) => d.domain) }]
        : [],
    ),
  ].sort(
    (a, b) => Number(!a.app) - Number(!b.app) || a.label.localeCompare(b.label),
  )
  const known =
    sources.some((s) => selectionValue({ source: s.id }) === current) ||
    groups.some(
      (g) =>
        (g.app !== '' && selectionValue({ app: g.app }) === current) ||
        g.domains.some((d) => selectionValue({ scope: d }) === current),
    )

  return (
    <NativeSelect
      aria-label={t('scope.label')}
      value={current}
      className="max-w-64 min-w-0"
      onChange={(e) => onChange(parseSelection(e.target.value))}
    >
      {known ? null : (
        <option value={current}>{value.scope ?? value.app ?? ''}</option>
      )}
      {sources.map((s) => (
        <option key={s.id} value={selectionValue({ source: s.id })}>
          {s.label}
        </option>
      ))}
      {groups.map((g) => (
        <optgroup key={`${g.app}|${g.label}`} label={g.label}>
          {g.app ? (
            <option value={selectionValue({ app: g.app })}>
              {t('scope.wholeApp', { app: g.app })}
            </option>
          ) : null}
          {g.domains.map((d) => (
            <option key={d} value={selectionValue({ scope: d })}>
              {d}
            </option>
          ))}
        </optgroup>
      ))}
    </NativeSelect>
  )
}

// ref: 237fc1248286
