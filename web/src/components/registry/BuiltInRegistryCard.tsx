import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { useRegistryStatus } from '../../queries/registry'
import { RegistryStatusBadge } from '../RegistrySettingsCard'

export function BuiltInRegistryCard() {
  const { t } = useTranslation('settings')
  const { data } = useRegistryStatus()
  if (!data) return null
  const active = data.enabled
  const body =
    active && data.host
      ? t('builtInRegistry.activeBody', { host: data.host })
      : t('builtInRegistry.body')
  return (
    <SettingsSection
      id="built-in-registry"
      icon={<ServerGlassIcon className="size-5" />}
      title={
        active ? t('builtInRegistry.titleActive') : t('builtInRegistry.title')
      }
      description={body}
      summary={body}
      keywords="registry docker images built-in host"
      status={active ? <RegistryStatusBadge status={data.status} /> : undefined}
      actions={
        <Button
          variant={active ? 'outline' : 'default'}
          size="sm"
          render={<Link to="/settings/registry" />}
        >
          {active ? t('builtInRegistry.manage') : t('builtInRegistry.setUp')}
        </Button>
      }
    >
      {null}
    </SettingsSection>
  )
}
