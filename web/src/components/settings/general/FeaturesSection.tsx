import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from '../../settingsKit/SettingsSection'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { SystemStatus } from '../../../queries/systemStatus'

/** Which optional backend features this instance has wired up. */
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
      // Without the daemon nothing can run, so this is not just an unset option.
      offTone: 'text-tone-danger',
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
      <ul className="grid grid-cols-1 gap-x-4 gap-y-2.5 px-4 py-3 @md/page:@max-[58rem]/page:grid-cols-2">
        {items.map((item) => (
          <li key={item.label} className="flex items-center gap-2.5 text-sm">
            {item.on ? (
              <CircleCheckGlassIcon
                aria-hidden="true"
                className="size-5 shrink-0 text-tone-success"
              />
            ) : (
              <CircleXGlassIcon
                aria-hidden="true"
                className={cn(
                  'size-5 shrink-0',
                  item.offTone ?? 'text-tone-warning',
                )}
              />
            )}
            <span className="min-w-0 flex-1 text-foreground">{item.label}</span>
            <span
              className={cn(
                'shrink-0 text-xs',
                item.on
                  ? 'text-muted-foreground'
                  : ['font-medium', item.offTone ?? 'text-tone-warning'],
              )}
            >
              {item.text}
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
