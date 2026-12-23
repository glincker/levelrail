import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { BrandMarkGlyph } from '../../BrandMarkGlyph'
import { SettingRow } from '../../settingsKit/SettingRow'
import { SettingsSection } from '../../settingsKit/SettingsSection'
import { useBrand } from '../../../hooks/useBrand'
import {
  DASHBOARD_URL_ANCHOR,
  dashboardUrlQueryOptions,
} from '../../../queries/dashboardUrl'
import { updatesQueryOptions } from '../../../queries/updates'

/** Identity of this instance: version, public dashboard URL and help links. */
export function InstanceSection() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const brand = useBrand()
  const updates = useQuery(updatesQueryOptions())
  const dashboard = useQuery(dashboardUrlQueryOptions())
  const url = dashboard.data?.dashboard_url
  const links = [
    { href: brand.DocsURL, label: t('generalPage.product.docs') },
    { href: brand.SupportURL, label: t('generalPage.product.support') },
    {
      href: brand.SupportEmail ? `mailto:${brand.SupportEmail}` : '',
      label: t('generalPage.product.email'),
    },
  ].filter((l) => l.href)

  return (
    <SettingsSection
      id="platform"
      icon={<BrandMarkGlyph />}
      title={t('general.sections.platform.title', { ns: 'settingsSections' })}
    >
      <SettingRow
        label={t('general.instance.dashboardUrl', { ns: 'settingsSections' })}
        hint={t('general.instance.dashboardUrlHint', {
          ns: 'settingsSections',
        })}
        status={
          dashboard.data ? (
            <span className="font-mono text-xs break-all text-foreground">
              {url || t('general.instance.unset', { ns: 'settingsSections' })}
            </span>
          ) : null
        }
        control={
          <Button
            size="sm"
            variant={url ? 'outline' : 'default'}
            nativeButton={false}
            render={
              <Link
                to="/settings/platform/addresses"
                hash={DASHBOARD_URL_ANCHOR}
              />
            }
          >
            {t(url ? 'general.instance.change' : 'general.instance.setUrl', {
              ns: 'settingsSections',
            })}
          </Button>
        }
      />
      <SettingRow
        label={t('general.instance.version', { ns: 'settingsSections' })}
        status={
          updates.data ? (
            <>
              <span className="font-mono text-xs text-foreground">
                {updates.data.current_version}
              </span>
              <Badge
                variant={updates.data.update_available ? 'warning' : 'success'}
              >
                {updates.data.update_available
                  ? t('generalPage.product.updateAvailable')
                  : t('generalPage.product.upToDate')}
              </Badge>
            </>
          ) : null
        }
        control={
          <Button
            size="sm"
            variant="outline"
            nativeButton={false}
            render={<Link to="/settings/updates" />}
          >
            {t('general.instance.releases', { ns: 'settingsSections' })}
          </Button>
        }
      />
      {links.length > 0 ? (
        <SettingRow
          label={t('general.instance.help', { ns: 'settingsSections' })}
          control={links.map((l) => (
            <Button
              key={l.href}
              size="sm"
              variant="ghost"
              nativeButton={false}
              render={<a href={l.href} target="_blank" rel="noreferrer" />}
            >
              {l.label}
            </Button>
          ))}
        />
      ) : null}
    </SettingsSection>
  )
}
