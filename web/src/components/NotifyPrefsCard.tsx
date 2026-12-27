import { useTranslation } from 'react-i18next'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import {
  usePushPreferences,
  useSavePushPreferences,
  type PushPreferences,
} from '../queries/notifyPrefs'
import { useProjectListOptional } from '../queries/projects'

const LEVELS = ['', 'warning', 'critical'] as const

/** The signed in user's own browser push choices, by severity and project. */
export function NotifyPrefsCard() {
  const { t } = useTranslation('integrations')
  const { data: prefs } = usePushPreferences()
  const { data: projects } = useProjectListOptional()
  const save = useSavePushPreferences()
  if (!prefs) return null
  const update = (change: Partial<PushPreferences>) =>
    save.mutate({ ...prefs, ...change })
  const toggle = (id: string) =>
    update({
      muted_projects: prefs.muted_projects.includes(id)
        ? prefs.muted_projects.filter((p) => p !== id)
        : [...prefs.muted_projects, id],
    })

  return (
    <SettingsSection
      id="push-preferences"
      className="@4xl:col-span-2"
      icon={<BellRingGlassIcon className="size-4" />}
      title={t('pushPrefs.title')}
      description={t('pushPrefs.description')}
    >
      <div className="space-y-3 text-sm">
        <div
          role="group"
          aria-label={t('pushPrefs.severity')}
          className="flex flex-wrap items-center gap-2"
        >
          <span>{t('pushPrefs.severity')}</span>
          {LEVELS.map((level) => (
            <Button
              key={level}
              size="sm"
              variant={prefs.min_severity === level ? 'default' : 'outline'}
              aria-pressed={prefs.min_severity === level}
              disabled={save.isPending}
              onClick={() => update({ min_severity: level })}
            >
              {t(`pushPrefs.level.${level || 'all'}`)}
            </Button>
          ))}
        </div>
        {projects?.length ? (
          <fieldset className="space-y-1">
            <legend>{t('pushPrefs.projects')}</legend>
            {projects.map((p) => (
              <label key={p.id} className="flex items-center gap-2">
                <input
                  type="checkbox"
                  checked={!prefs.muted_projects.includes(p.id)}
                  disabled={save.isPending}
                  onChange={() => toggle(p.id)}
                />
                {p.name}
              </label>
            ))}
          </fieldset>
        ) : null}
        {save.error ? (
          <p role="alert" className="text-destructive">
            {save.error.message}
          </p>
        ) : null}
      </div>
    </SettingsSection>
  )
}

// ref: ffb8b20a8c9f
