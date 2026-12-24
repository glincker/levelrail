import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  GlobeGlassIcon,
  MonitorGlassIcon,
} from '@thesvg/ui-react'
import { GlassTile } from '@/components/ui/glass-tile'
import { HeroStat, HeroStats, PageHero } from '@/components/ui/page-hero'
import type {
  EffectiveSessionPolicy,
  InstanceSessionPolicy,
} from '@/queries/sessionPolicy'
import { parseGoDuration } from '@/lib/goDuration'
import { usePolicySentence } from './usePolicySentence'

/** What the policy means for the reader, in one sentence. */
export function SessionPolicyHero({
  effective,
  instance,
}: {
  effective: EffectiveSessionPolicy
  instance?: InstanceSessionPolicy
}) {
  const { t } = useTranslation('sso')
  const sentence = usePolicySentence()
  return (
    <PageHero
      stats={
        <HeroStats label={t('policy.hero.stats')}>
          {instance ? (
            <HeroStat
              icon={<MonitorGlassIcon />}
              label={t('policy.hero.live')}
              value={instance.live_sessions}
              render={(props) => <a href="#sign-out" {...props} />}
            />
          ) : null}
          <HeroStat
            icon={<GlobeGlassIcon />}
            label={t('policy.hero.address')}
            value={
              <span className="text-sm break-all">
                {effective.your_address}
              </span>
            }
            render={(props) => <a href="#recovery" {...props} />}
          />
        </HeroStats>
      }
    >
      <div className="flex items-center gap-3">
        <GlassTile size="lg">
          <ClockGlassIcon />
        </GlassTile>
        <div className="min-w-0">
          <p className="text-xs text-muted-foreground">
            {t('policy.hero.yours')}
          </p>
          <p className="text-base font-semibold text-pretty">
            {sentence({
              idle: parseGoDuration(effective.idle_timeout) ?? 0,
              lifetime: parseGoDuration(effective.max_lifetime) ?? 0,
              you: true,
            })}
          </p>
          {effective.remembered ? (
            <p className="text-xs text-muted-foreground">
              {t('policy.hero.remembered')}
            </p>
          ) : null}
        </div>
      </div>
    </PageHero>
  )
}
