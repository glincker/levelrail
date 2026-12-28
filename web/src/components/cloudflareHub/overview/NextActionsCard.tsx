import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ZapGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { featureState, ROLL_FEATURE } from '@/lib/cloudflareHub'
import type { CloudflareCheck } from '../../../queries/cloudflareHub'
import { useCloudflareOverview } from '../../../queries/cloudflareOverview'
import { asList } from '../../../lib/utils'
import { needsMapping, type MappedDomain } from '../mapping/domainMapModel'
import { MapDialog } from '../mapping/DomainMapCard'
import { useDomainMap } from '../mapping/useDomainMap'
import type { DnsFocus } from '../tabRegistry'
import { nextActions, type NextAction } from './nextActionsModel'
import { CARD_SURFACE, CardHead, StatusPill } from './overviewTone'

export function NextActionsCard({
  check,
  canWrite,
  onSelectTab,
}: Readonly<{
  check: CloudflareCheck
  canWrite: boolean
  onSelectTab: (id: string, focus?: DnsFocus) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const map = useDomainMap()
  const overview = useCloudflareOverview(true).data
  const [picked, setPicked] = useState<MappedDomain[] | null>(null)
  if (map.isPending) return null
  const open = map.rows.filter((r) => needsMapping(r.state))
  const actions = nextActions({
    missingScopes: asList(check.features)
      .filter(
        (f) => f.feature !== ROLL_FEATURE && featureState(f) === 'missing',
      )
      .map((f) => f.missing_scope || f.feature),
    unmapped: open.map((r) => r.domain),
    tunnels: map.tunnels,
    zones: map.zones,
    expiringCerts: asList(overview?.certs?.expiring).map((c) => c.hostname),
    drift: overview?.drift?.total ?? 0,
  })
  const run = (a: NextAction) => {
    if (a.key === 'unmapped') setPicked(open)
    else if (a.tab) onSelectTab(a.tab, a.focus)
  }
  return (
    <section aria-label={t('next.title')} className={CARD_SURFACE}>
      <CardHead
        tone={actions[0]?.tone ?? 'success'}
        icon={ZapGlassIcon}
        title={t('next.title')}
      />
      {actions.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('next.clear')}</p>
      ) : (
        <ul className="divide-y divide-border">
          {actions.map((a) => (
            <li key={a.key} className="flex flex-wrap items-center gap-2 py-2">
              <StatusPill tone={a.tone}>{t(`next.tone.${a.tone}`)}</StatusPill>
              <p className="min-w-0 flex-1 basis-52 text-sm break-words">
                {t(`next.item.${a.key}`, { count: a.count, name: a.name })}
              </p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={a.key === 'unmapped' && !canWrite}
                onClick={() => run(a)}
              >
                {t(`next.action.${a.key}`)}
              </Button>
            </li>
          ))}
        </ul>
      )}
      {picked ? (
        <MapDialog rows={picked} onClose={() => setPicked(null)} />
      ) : null}
    </section>
  )
}

// ref: 40d9fb533d5e
