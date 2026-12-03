import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { SettingRows } from '@/components/ui/setting-row'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { RuntimeSettingRow } from '../settings/RuntimeSettingRow'
import { IpCaRootSection } from './IpCaRootSection'

const IP_HOSTING_KEYS = [
  'ingress.ip_hosting',
  'ingress.ip_lan_addresses',
  'ingress.ip_cert_profile',
  'ingress.ip_renew_alert_hours',
]

export function DashboardIpCard() {
  const { t } = useTranslation('ipAccess')
  const isRoot = useIsRoot()
  const { data } = useRuntimeSettings()
  const all = data?.settings ?? []
  const rows = IP_HOSTING_KEYS.flatMap((key) =>
    all.filter((s) => s.key === key),
  )
  if (rows.length === 0) return null
  const defaultApp = String(
    all.find((s) => s.key === 'ingress.default_app')?.value ?? '',
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LockGlassIcon className="size-5" aria-hidden="true" />
          {t('dashboardIp.title')}
        </CardTitle>
        <CardDescription>{t('dashboardIp.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-xs text-muted-foreground">
          {t('dashboardIp.publicUnproven')}
        </p>
        {defaultApp ? (
          <p className="text-xs text-tone-warning">
            {t('dashboardIp.blockedByDefaultApp', { app: defaultApp })}
          </p>
        ) : null}
        <SettingRows>
          {rows.map((setting) => (
            <RuntimeSettingRow
              key={setting.key}
              setting={setting}
              canEdit={isRoot}
            />
          ))}
        </SettingRows>
        <IpCaRootSection isRoot={isRoot} />
      </CardContent>
    </Card>
  )
}

// ref: 1bd5a854d86d
