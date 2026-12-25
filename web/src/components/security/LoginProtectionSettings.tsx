import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { ACCOUNT_PASSKEYS_ANCHOR } from '../account/UnlinkProviderButton'
import { RuntimeSettingRow } from '../settings/RuntimeSettingRow'

const KEYS = [
  'auth.engine_rate_limit_per_ip',
  'auth.engine_rate_limit_per_email',
  'auth.mfa_max_failures',
  'auth.mfa_lockout',
] as const

/** The limits behind login protection, and the caller's own second factor. */
export function LoginProtectionSettings({
  twoFactor,
  passkeys,
}: {
  twoFactor: boolean
  passkeys: number
}) {
  const { t } = useTranslation('inlineSettings')
  const isRoot = useIsRoot()
  const { data, error } = useRuntimeSettings(KEYS)
  const rows = KEYS.flatMap(
    (key) => data?.settings.find((s) => s.key === key) ?? [],
  )
  const link = (primary: boolean) =>
    buttonVariants({ variant: primary ? 'default' : 'outline', size: 'sm' })
  return (
    <SettingRows>
      <SettingRow
        title={t('login.secondFactor')}
        description={t('login.secondFactorHint')}
        badge={
          <Badge variant={twoFactor || passkeys > 0 ? 'success' : 'warning'}>
            {twoFactor || passkeys > 0 ? t('login.on') : t('login.off')}
          </Badge>
        }
      >
        <div className="flex flex-wrap gap-2">
          <Link
            to="/settings/account"
            hash="two-factor"
            className={link(!twoFactor && passkeys === 0)}
          >
            {twoFactor ? t('login.manageTwoFactor') : t('login.setUpTwoFactor')}
          </Link>
          <Link
            to="/settings/account"
            hash={ACCOUNT_PASSKEYS_ANCHOR}
            className={link(false)}
          >
            {passkeys > 0 ? t('login.managePasskeys') : t('login.addPasskey')}
          </Link>
        </div>
      </SettingRow>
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
