import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from '../../settingsKit/SettingsSection'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { SystemStatus } from '../../../queries/systemStatus'

/** Which optional backend features this instance has wired up, two per row. */
export function FeaturesSection({ status }: { status: SystemStatus }) {
  const { t } = useTranslation(['settingsSections', 'settings'])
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
      actions={
        items.some((i) => !i.on) ? (
          <Link
            to="/settings/system-status"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('doctorPage.title', { ns: 'settings' })}
          </Link>
        ) : null
      }
    >
      <ul className="grid grid-cols-2 gap-2 px-4 py-4 lg:grid-cols-4">
        {items.map((item) => (
          <li
            key={item.label}
            className={cn(
              'flex items-center gap-2.5 rounded-lg border px-3 py-2.5 text-sm',
              item.on
                ? 'border-border bg-muted/40'
                : 'border-tone-danger-border bg-tone-danger-soft',
            )}
          >
            {item.on ? (
              <CircleCheckGlassIcon
                aria-hidden="true"
                className="size-5 shrink-0 text-tone-success"
              />
            ) : (
              <CircleXGlassIcon
                aria-hidden="true"
                className="size-5 shrink-0 text-tone-danger"
              />
            )}
            <span className="min-w-0">
              <span className="block font-medium text-foreground">
                {item.label}
              </span>
              <span
                className={item.on ? 'sr-only' : 'block text-muted-foreground'}
              >
                {item.text}
              </span>
            </span>
          </li>
        ))}
      </ul>
      {!status.docker_connected && status.docker_error ? (
        <p className="px-4 py-3 text-sm break-words text-muted-foreground">
          {status.docker_error}
        </p>
      ) : null}
    </SettingsSection>
  )
}
