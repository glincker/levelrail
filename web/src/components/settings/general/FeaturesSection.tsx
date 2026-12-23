import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from '../../settingsKit/SettingsSection'
import type { SystemStatus } from '../../../queries/systemStatus'

/** Which optional backend features this instance has wired up, two per row. */
export function FeaturesSection({ status }: { status: SystemStatus }) {
  const { t } = useTranslation('settingsSections')
  const configured = t('general.sections.features.configured')
  const missing = t('general.sections.features.notConfigured')
  const items = [
    {
      label: t('general.sections.features.secrets'),
      on: status.secrets_configured,
      text: status.secrets_configured ? configured : missing,
    },
    {
      label: t('general.sections.features.telemetry'),
      on: status.telemetry_configured,
      text: status.telemetry_configured ? configured : missing,
    },
    {
      label: t('general.sections.features.alerts'),
      on: status.alerts_configured,
      text: status.alerts_configured ? configured : missing,
    },
    {
      label: t('general.sections.features.docker'),
      on: status.docker_connected,
      text: t(
        status.docker_connected
          ? 'general.sections.features.connected'
          : 'general.sections.features.notConnected',
      ),
    },
  ]
  return (
    <SettingsSection
      id="features"
      icon={<CircleCheckGlassIcon size="1.4em" />}
      title={t('general.sections.features.title')}
      description={t('general.sections.features.summary', {
        configured: items.filter((i) => i.on).length,
        total: items.length,
      })}
    >
      <ul className="grid gap-x-6 gap-y-2 px-4 py-3 sm:grid-cols-2">
        {items.map((item) => (
          <li
            key={item.label}
            className="flex items-center justify-between gap-3 text-sm"
          >
            <span className="min-w-0 text-foreground">{item.label}</span>
            <span className="inline-flex shrink-0 items-center gap-1.5 text-muted-foreground">
              {item.on ? (
                <CircleCheckGlassIcon
                  aria-hidden="true"
                  className="size-4 text-tone-success"
                />
              ) : (
                <CircleXGlassIcon
                  aria-hidden="true"
                  className="size-4 text-tone-danger"
                />
              )}
              {item.text}
            </span>
          </li>
        ))}
      </ul>
      {!status.docker_connected && status.docker_error ? (
        <p className="px-4 py-3 text-xs break-words text-muted-foreground">
          {status.docker_error}
        </p>
      ) : null}
    </SettingsSection>
  )
}
