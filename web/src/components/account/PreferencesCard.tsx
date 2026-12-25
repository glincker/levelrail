import { useEffect, useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  ClockGlassIcon,
  LanguagesGlassIcon,
  PaletteGlassIcon,
  RocketGlassIcon,
  RotateCcwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import {
  Card,
  CardAction,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { SaveStatus } from '@/components/ui/save-status'
import { SearchSelect } from '@/components/ui/search-select'
import { Switch } from '@/components/ui/switch'
import { InfoTip } from '@/components/ui/info-tip'
import { SettingsCardSkeleton } from '../settings/SettingsSkeletons'
import { RailRow } from './AccountCardStates'
import { DEFAULT_PREFERENCES } from './preferenceDefaults'
import { LanguageSelect } from '../language/LanguageSelect'
import { LandingSelect } from './LandingSelect'
import { landingFor, useZoneOptions } from './preferenceOptions'
import { ThemeChoice, type ThemeValue } from './ThemeChoice'
import { useAutoSavePreferences } from './useAutoSavePreferences'
import { UserAvatar } from './UserAvatar'
import { setVisibleInterval } from '../../lib/pageVisibility'
import { zoneClock } from '../../lib/timezoneOptions'
import { browserTimezone } from '../../lib/userPreferences'
import { useQuickstartRestore } from '../../queries/meQuickstart'
import {
  preferencesQueryOptions,
  type Preferences,
} from '../../queries/accountSelf'
import { useSession } from '../../queries/security'

// One width for every picker in the rail, so their edges line up.
const CONTROL = 'w-44 md:w-48'

function QuickstartRow() {
  const { t } = useTranslation('getStarted')
  const quickstart = useQuickstartRestore({
    done: t('quickstart.shownAgain'),
    failed: t('quickstart.showAgainFailed'),
  })
  if (!quickstart.canRestore) return null
  return (
    <RailRow
      icon={
        <GlassTile size="sm">
          <RocketGlassIcon />
        </GlassTile>
      }
      title={t('quickstart.title')}
      info={
        <InfoTip label={t('quickstart.title')}>
          {t('quickstart.showAgainHint')}
        </InfoTip>
      }
      control={
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={quickstart.pending}
          onClick={quickstart.restore}
        >
          {t('quickstart.showAgain')}
        </Button>
      }
    />
  )
}

/** The wall clock of the chosen zone, so a wrong pick is obvious at once. */
function ZoneClock({ zone }: { zone: string }) {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const stop = setVisibleInterval(() => setNow(new Date()), 30_000)
    return () => stop()
  }, [])
  return (
    <span className="tabular-nums">
      {zoneClock(zone, now)} {zone.split('/').pop()?.replaceAll('_', ' ')}
    </span>
  )
}

const THEME_LABEL = {
  system: 'preferences.themeBrowser',
  light: 'preferences.themeLight',
  dark: 'preferences.themeDark',
} as const

function PreferencesForm({ saved }: { saved: Preferences }) {
  const { t } = useTranslation('account')
  const { data: session } = useSession()
  const { draft, apply, patch, save } = useAutoSavePreferences(saved)
  const [now, setNow] = useState(() => new Date())
  const themeLabelId = useId()
  const zoneId = useId()
  const languageId = useId()
  const landingId = useId()
  const gravatarId = useId()
  const zoneOptions = useZoneOptions(now)
  const isDefault =
    JSON.stringify(draft) === JSON.stringify(DEFAULT_PREFERENCES)

  const themeValue: ThemeValue = draft.theme === '' ? 'system' : draft.theme

  return (
    <>
      <CardHeader className="items-center">
        <CardTitle className="flex items-center gap-2">
          {t('preferences.title')}
          <InfoTip label={t('preferences.title')}>
            {t('preferences.description')}
          </InfoTip>
        </CardTitle>
        <CardAction className="flex items-center gap-1 self-center">
          <SaveStatus
            state={
              save.isPending ? 'saving' : save.isSuccess ? 'saved' : 'idle'
            }
          />
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t('preferences.reset')}
            title={t('preferences.reset')}
            disabled={isDefault || save.isPending}
            onClick={() => apply(DEFAULT_PREFERENCES)}
          >
            <RotateCcwGlassIcon aria-hidden="true" />
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="-mt-4 -mb-2">
        <RailRow
          icon={
            <GlassTile size="sm">
              <ClockGlassIcon />
            </GlassTile>
          }
          title={<label htmlFor={zoneId}>{t('preferences.timezone')}</label>}
          info={
            <InfoTip label={t('preferences.timezone')}>
              {t('preferences.timezoneHint')}
            </InfoTip>
          }
          hint={<ZoneClock zone={draft.timezone || browserTimezone()} />}
          control={
            <SearchSelect
              id={zoneId}
              className={CONTROL}
              options={zoneOptions}
              value={draft.timezone}
              onValueChange={(v) => patch({ timezone: v })}
              groupLabels={{
                common: t('preferences.zonesCommon'),
                all: t('preferences.zonesAll'),
              }}
              searchPlaceholder={t('preferences.zoneSearch')}
              emptyMessage={t('preferences.zoneEmpty')}
              onOpenChange={(open) => {
                if (open) setNow(new Date())
              }}
            />
          }
        />
        <RailRow
          icon={
            <GlassTile size="sm">
              <LanguagesGlassIcon />
            </GlassTile>
          }
          title={
            <label htmlFor={languageId}>{t('preferences.language')}</label>
          }
          info={
            <InfoTip label={t('preferences.language')}>
              {t('preferences.languageHint')}
            </InfoTip>
          }
          control={
            <LanguageSelect
              id={languageId}
              className={CONTROL}
              allowDefault
              value={draft.language}
              onChange={(v) => patch({ language: v })}
            />
          }
        />
        <RailRow
          icon={
            <GlassTile size="sm">
              <PaletteGlassIcon />
            </GlassTile>
          }
          title={<span id={themeLabelId}>{t('preferences.theme')}</span>}
          info={
            <InfoTip label={t('preferences.theme')}>
              {t('preferences.themeHint')}
            </InfoTip>
          }
          hint={t(THEME_LABEL[themeValue])}
          control={
            <ThemeChoice
              compact
              value={themeValue}
              labelledBy={themeLabelId}
              onChange={(v) => patch({ theme: v })}
            />
          }
        />
        <RailRow
          icon={
            <GlassTile size="sm">
              {landingFor(draft.landing_page).icon}
            </GlassTile>
          }
          title={<label htmlFor={landingId}>{t('preferences.landing')}</label>}
          info={
            <InfoTip label={t('preferences.landing')}>
              {t('preferences.landingHint')}
            </InfoTip>
          }
          control={
            <div className={CONTROL}>
              <LandingSelect
                hideIcon
                id={landingId}
                value={draft.landing_page}
                onChange={(v) => patch({ landing_page: v })}
              />
            </div>
          }
        />
        <RailRow
          icon={
            <UserAvatar
              name={session.display_name || session.username}
              seed={session.username}
              email={
                session.username.includes('@') ? session.username : undefined
              }
              gravatar={draft.gravatar}
              size="sm"
            />
          }
          title={
            <label htmlFor={gravatarId}>{t('preferences.gravatar')}</label>
          }
          info={
            <InfoTip label={t('preferences.gravatar')}>
              {t('preferences.gravatarHint')}
            </InfoTip>
          }
          control={
            <Switch
              id={gravatarId}
              checked={draft.gravatar}
              onCheckedChange={(checked) => patch({ gravatar: checked })}
            />
          }
        />
        <QuickstartRow />
        <Link
          to="/settings/appearance"
          className={cn(
            buttonVariants({ variant: 'link', size: 'sm' }),
            'px-0',
          )}
        >
          {t('preferences.moreAppearance')}
          <ArrowRightGlassIcon aria-hidden="true" />
        </Link>
      </CardContent>
    </>
  )
}

export function PreferencesCard() {
  const { t } = useTranslation('account')
  const prefs = useQuery(preferencesQueryOptions())

  if (prefs.isPending) return <SettingsCardSkeleton rows={4} />
  if (prefs.isError) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('preferences.title')}</CardTitle>
        </CardHeader>
        <CardContent>
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription className="flex items-center justify-between gap-3">
              <span>{t('common.loadFailed')}</span>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void prefs.refetch()}
              >
                {t('common.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        </CardContent>
      </Card>
    )
  }
  return (
    <Card id="preferences" className="scroll-mt-24">
      <PreferencesForm saved={prefs.data} />
    </Card>
  )
}
