import { useTranslation } from 'react-i18next'
import {
  GlobeGlassIcon,
  ListGlassIcon,
  ShieldCheckGlassIcon,
  ShieldGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { InfoTip } from '@/components/ui/info-tip'
import { HeroStat, HeroStats, PageHero } from '@/components/ui/page-hero'
import { Skeleton } from '@/components/ui/skeleton'
import { useExposure } from '../../queries/exposure'
import { useFirewallRules } from '../../queries/firewallRules'
import { useHostFirewall } from '../../queries/hostFirewall'
import { AddFirewallRuleDialog } from './AddFirewallRuleDialog'
import {
  firewallState,
  hostFacts,
  publishedRows,
  type FirewallState,
} from './firewallState'

const TONE: Record<FirewallState, GlassTileTone> = {
  protected: 'success',
  off: 'warning',
  unmanaged: 'accent',
  unknown: 'muted',
}

const BADGE = {
  protected: 'success',
  off: 'warning',
  unmanaged: 'info',
  unknown: 'muted',
} as const

/** The firewall's state, its tool, the real counts and Add rule. */
export function FirewallHero() {
  const { t } = useTranslation('settings')
  const host = useHostFirewall()
  const exposure = useExposure(false)
  const { data: rules } = useFirewallRules()
  const state = firewallState(host.data)
  const backend = host.data ? hostFacts(host.data).backend : undefined
  const loading = <Skeleton className="h-6 w-8" />

  return (
    <PageHero
      middle={<AddFirewallRuleDialog />}
      stats={
        <HeroStats label={t('firewallPage.statsLabel')}>
          {exposure.isError ? null : (
            <>
              <HeroStat
                icon={<GlobeGlassIcon />}
                label={t('firewallPage.statOpen')}
                value={exposure.data ? exposure.data.exposed : loading}
                render={(props) => <a href="#published" {...props} />}
              />
              <HeroStat
                icon={<ListGlassIcon />}
                label={t('firewallPage.statPublished')}
                value={
                  exposure.data
                    ? publishedRows(exposure.data, host.data).length
                    : loading
                }
                render={(props) => <a href="#published" {...props} />}
              />
            </>
          )}
          <HeroStat
            icon={<ShieldGlassIcon />}
            label={t('firewallPage.statRules')}
            value={rules.length}
            render={(props) => <a href="#rules" {...props} />}
          />
        </HeroStats>
      }
    >
      <div className="flex items-center gap-3">
        <GlassTile tone={TONE[state]} size="lg">
          <ShieldCheckGlassIcon />
        </GlassTile>
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h1 className="text-xl font-semibold">{t('firewallPage.title')}</h1>
            <InfoTip label={t('firewallPage.title')}>
              {t('firewallPage.description')}
            </InfoTip>
            <Badge variant={BADGE[state]}>
              {t(`firewallPage.state.${state}`)}
            </Badge>
          </div>
          {backend ? (
            <p className="text-sm text-muted-foreground">
              {backend === 'none' ? t('firewallPage.toolNone') : backend}
            </p>
          ) : null}
        </div>
      </div>
    </PageHero>
  )
}
