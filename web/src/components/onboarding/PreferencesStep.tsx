import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Field, FieldLabel } from '@/components/ui/field'
import { SaveStatus } from '@/components/ui/save-status'
import { SearchSelect } from '@/components/ui/search-select'
import { Skeleton } from '@/components/ui/skeleton'
import { LandingSelect } from '../account/LandingSelect'
import { useChangeLanguage } from '../../hooks/useChangeLanguage'
import { useZoneOptions } from '../account/preferenceOptions'
import { LanguageSelect } from '../language/LanguageSelect'
import { useAutoSavePreferences } from '../account/useAutoSavePreferences'
import { ChoiceGroup, type Choice } from '../settings/ChoiceGroup'
import { ThemeCards } from '../settings/appearance/ThemeCards'
import { useTheme, type Theme } from '../ThemeProvider'
import { AppearanceLinkButton } from '../settings/AppearanceLinkCard'
import { setDensity, useDensity, type Density } from '../../lib/density'
import {
  preferencesQueryOptions,
  type Preferences,
} from '../../queries/accountSelf'

function PreferenceRows({ saved }: { saved: Preferences }) {
  const { t } = useTranslation('onboarding')
  const { t: ta } = useTranslation('account')
  const { t: ts } = useTranslation('settings')
  const { draft, patch, save } = useAutoSavePreferences(saved)
  const density = useDensity()
  const [now, setNow] = useState(() => new Date())
  const zoneId = useId()
  const languageId = useId()
  const landingId = useId()
  const zoneOptions = useZoneOptions(now)

  const densityOptions: Choice<Density>[] = (
    ['compact', 'comfortable'] as const
  ).map((v) => ({
    value: v,
    label: ts(`generalPage.density.${v}`),
    hint: ts(`appearancePage.density.${v}Hint`),
    isDefault: v === 'compact',
    isRecommended: v === 'compact',
  }))
  // Unset means "follow the browser", so show what that resolves to without saving it.
  const { language } = useChangeLanguage()
  const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const { theme, setTheme } = useTheme()
  const pickTheme = (next: Theme) => {
    if (next !== 'oled') return patch({ theme: next })
    // OLED belongs to this device: a saved account theme would win over it on the next load.
    if (draft.theme !== '') patch({ theme: '' })
    setTheme('oled')
  }

  return (
    <div className="space-y-5">
      <section className="space-y-2">
        <ThemeCards
          label={ts('appearancePage.hub.theme.title')}
          value={theme}
          onChange={pickTheme}
        />
        <p className="text-sm text-muted-foreground">
          {t('preferences.darkOrOled')}
        </p>
      </section>
      <ChoiceGroup
        label={ts('generalPage.density.title')}
        value={density}
        options={densityOptions}
        onChange={setDensity}
        className="sm:grid-cols-2"
        defaultLabel={ts('appearancePage.defaultBadge')}
        recommendedLabel={ts('appearancePage.recommendedBadge')}
      />
      <div className="grid gap-3 sm:grid-cols-3">
        <Field>
          <FieldLabel htmlFor={languageId}>
            {ta('preferences.language')}
          </FieldLabel>
          <LanguageSelect
            id={languageId}
            allowDefault
            value={draft.language || language}
            onChange={(v) => patch({ language: v })}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={zoneId}>{ta('preferences.timezone')}</FieldLabel>
          <SearchSelect
            id={zoneId}
            options={zoneOptions}
            value={draft.timezone || browserZone}
            onValueChange={(v) => patch({ timezone: v })}
            groupLabels={{
              common: ta('preferences.zonesCommon'),
              all: ta('preferences.zonesAll'),
            }}
            searchPlaceholder={ta('preferences.zoneSearch')}
            emptyMessage={ta('preferences.zoneEmpty')}
            onOpenChange={(open) => {
              if (open) setNow(new Date())
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={landingId}>
            {ta('preferences.landing')}
          </FieldLabel>
          <LandingSelect
            id={landingId}
            value={draft.landing_page}
            onChange={(v) => patch({ landing_page: v })}
          />
        </Field>
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <AppearanceLinkButton />
        <SaveStatus
          state={save.isPending ? 'saving' : save.isSuccess ? 'saved' : 'idle'}
        />
      </div>
    </div>
  )
}

/** PreferencesStep is the compact version of Settings, Appearance and Account preferences; every change saves at once. */
export function PreferencesStep() {
  const prefs = useQuery(preferencesQueryOptions())
  return prefs.data ? (
    <PreferenceRows saved={prefs.data} />
  ) : (
    <Skeleton className="h-64 w-full" />
  )
}
