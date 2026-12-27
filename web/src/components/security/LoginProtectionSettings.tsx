import { useTranslation } from 'react-i18next'
import { SettingRows } from '@/components/ui/setting-row'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { LOGIN_LIMIT_KEYS } from '../../lib/securitySettingKeys'
import { RuntimeSettingRow } from '../settings/RuntimeSettingRow'

/** The limits behind login protection. */
export function LoginProtectionSettings() {
  const { t } = useTranslation('settings')
  const isRoot = useIsRoot()
  const { data, error } = useRuntimeSettings(LOGIN_LIMIT_KEYS)
  const rows = LOGIN_LIMIT_KEYS.flatMap(
    (key) => data?.settings.find((s) => s.key === key) ?? [],
  )
  return (
    <SettingRows>
      <p className="pb-3 text-sm text-muted-foreground">
        {t('securityPage.loginProtection.body')}
      </p>
      {rows.map((setting) => (
        <RuntimeSettingRow
          key={setting.key}
          setting={setting}
          canEdit={isRoot}
          plain
        />
      ))}
      {error && isRoot ? (
        <p role="alert" className="py-3 text-sm text-tone-danger">
          {error.message}
        </p>
      ) : null}
    </SettingRows>
  )
}

// ref: 170219413815
