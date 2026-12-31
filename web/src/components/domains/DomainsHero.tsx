import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  GlobeGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { GlassTile } from '@/components/ui/glass-tile'
import { InfoTip } from '@/components/ui/info-tip'
import { HeroStat, HeroStats, PageHero } from '@/components/ui/page-hero'
import { usePublicIp } from '../../lib/publicIp'
import { useAccessSetup } from '../../queries/accessSetup'
import type { ExpiryMark, StatusFilter } from './domainStats'
import { ExpiryStrip } from './ExpiryStrip'

// Four tiles share a phone width, so their icons would cover the labels.
const STAT_ICON = '@max-md/hero:hidden'

/** useReachLine picks the one line that says how this server is reached. */
function useReachLine(): string {
  const { t } = useTranslation('domains')
  const { data: setup } = useAccessSetup()
  const { ip } = usePublicIp()
  if (setup?.mode === 'tunnel') return t('hero.reach.tunnel')
  const domain = setup?.domain || setup?.current.primary_domain
  if (setup?.mode === 'domain' && domain) {
    return t('hero.reach.domain', { value: domain })
  }
  if (ip) return t('hero.reach.ip', { value: ip })
  return t('hero.reach.domain', { value: window.location.host })
}

/** The heading block shared by the hero and the first run hero. */
export function DomainsHeading({ children }: { children?: ReactNode }) {
  const { t } = useTranslation('domains')
  const reach = useReachLine()
  return (
    <div className="flex items-center gap-3">
      <GlassTile size="lg">
        <GlobeGlassIcon />
      </GlassTile>
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <h1 className="text-xl font-semibold">{t('page.title')}</h1>
          <InfoTip label={t('page.title')}>{t('page.description')}</InfoTip>
          {children}
        </div>
        <p className="text-sm wrap-anywhere text-muted-foreground">{reach}</p>
      </div>
    </div>
  )
}

function FilterStat({
  filter,
  icon,
  label,
  value,
}: {
  filter: StatusFilter
  icon: ReactNode
  label: string
  value: number
}) {
  return (
    <HeroStat
      icon={icon}
      label={label}
      value={value}
      render={(props) => (
        <Link
          to="/domains"
          search={(prev) => ({
            ...prev,
            filter: filter === 'all' ? undefined : filter,
          })}
          replace
          {...props}
        />
      )}
    />
  )
}

export function DomainsHero({
  total,
  attention,
  expiring,
  httpsOff,
  actions,
  help,
  certificates = [],
}: {
  total: number
  attention: number
  expiring: number
  httpsOff: boolean | undefined
  actions: ReactNode
  help: ReactNode
  certificates?: ExpiryMark[]
}) {
  const { t } = useTranslation('domains')
  return (
    <PageHero
      middle={
        <div className="flex flex-wrap items-center gap-2">{actions}</div>
      }
      stats={
        <HeroStats label={t('hero.statsLabel')}>
          <FilterStat
            filter="all"
            icon={<GlobeGlassIcon className={STAT_ICON} />}
            label={t('hero.statDomains')}
            value={total}
          />
          <FilterStat
            filter="attention"
            icon={<TriangleAlertGlassIcon className={STAT_ICON} />}
            label={t('hero.statAttention')}
            value={attention}
          />
          <FilterStat
            filter="expiring"
            icon={<ClockGlassIcon className={STAT_ICON} />}
            label={t('hero.statExpiring')}
            value={expiring}
          />
          {httpsOff === undefined ? null : (
            <HeroStat
              icon={<ShieldCheckGlassIcon className={STAT_ICON} />}
              label={t('statusBar.httpsLabel')}
              value={httpsOff ? t('hero.httpsOff') : t('hero.httpsOn')}
              render={(props) => (
                <Link to="/settings/platform/https" {...props} />
              )}
            />
          )}
        </HeroStats>
      }
    >
      <DomainsHeading>{help}</DomainsHeading>
      <ExpiryStrip marks={certificates} />
    </PageHero>
  )
}
