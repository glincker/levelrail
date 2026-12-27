import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  LOGIN_LIMIT_KEYS,
  LOGIN_LINK_ENABLED_KEY,
  LOGIN_LINK_KEYS,
} from '../../lib/securitySettingKeys'
import { formatAbsolute } from '../../lib/dateFormat'
import { useRecoveryStatus } from '../../queries/accountRecovery'
import { useAuthEngineStatus } from '../../queries/authEngine'
import { useDockerGuard } from '../../queries/dockerGuard'
import { useLoginLinks } from '../../queries/loginLinks'
import { oauthSettingsQueryOptions } from '../../queries/oauth'
import { usePairings } from '../../queries/pairings'
import { usePasskeys } from '../../queries/passkeys'
import { usePrivateAccess } from '../../queries/privateAccess'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { useSession } from '../../queries/security'
import {
  codeLoginSettingsQueryOptions,
  signInRequestsQueryOptions,
  trustedDevicesQueryOptions,
  useUpdateCodeLoginSettings,
} from '../../queries/signIn'
import { useStaleSecrets } from '../../queries/staleSecrets'
import { useTwoFactorStatus } from '../../queries/twoFactor'
import {
  ACCOUNT_PASSKEYS_ANCHOR,
  ACCOUNT_PASSWORD_ANCHOR,
} from '../account/UnlinkProviderButton'
import { SignInRequestsList } from '../attention/SignInRequestsList'
import { AuthEngineCard } from '../AuthEngineCard'
import { BrandTile } from '../BrandLogoBadge'
import { DockerGuardCard } from '../DockerGuardCard'
import { PendingPairingsCard } from '../settings/PendingPairingsCard'
import { PrivateAccessCard } from '../settings/PrivateAccessCard'
import { LoginLinkControls } from '../settings/SignInAccessCard'
import type { StateItem } from '../settingsKit/StateBoard'
import { TrustedDevicesList } from '../SignInSecurityCards'
import { AccountRecoveryCard } from './AccountRecoveryCard'
import { LoginProtectionSettings } from './LoginProtectionSettings'
import { StaleSecretsCard } from './StaleSecretsCard'

// Product names, not translated copy.
const TAILSCALE = 'Tailscale'
const WIREGUARD = 'WireGuard'

export const SECURITY_GROUPS = ['account', 'server'] as const

/** Every security setting as a row: current state, tone and its one action. */
export function useSecurityItems(): StateItem[] {
  const { t } = useTranslation([
    'settings',
    'settingsSections',
    'signIn',
    'loginLinks',
    'inlineSettings',
    'accountRecovery',
    'privateAccess',
    'secretRotation',
  ])
  const isRoot = useIsRoot()
  const { data: session } = useSession()
  const { data: twoFactor } = useTwoFactorStatus()
  const { data: passkeys } = usePasskeys()
  const requests = useQuery(signInRequestsQueryOptions()).data
  const devices = useQuery(trustedDevicesQueryOptions()).data
  const codeLogin = useQuery(codeLoginSettingsQueryOptions()).data
  const updateCodeLogin = useUpdateCodeLoginSettings()
  const recovery = useRecoveryStatus().data
  const limits = useRuntimeSettings(LOGIN_LIMIT_KEYS).data?.settings
  const linkSettings = useRuntimeSettings(LOGIN_LINK_KEYS).data?.settings
  const links = useLoginLinks(isRoot).data
  const providers = useQuery({
    ...oauthSettingsQueryOptions(),
    enabled: isRoot,
    retry: false,
  }).data?.filter((p) => p.enabled).length
  const pairings = usePairings().data
  const engine = useAuthEngineStatus().data
  const guard = useDockerGuard().data
  const access = usePrivateAccess().data
  const stale = useStaleSecrets(isRoot).data

  const items: StateItem[] = []
  const account = (item: Omit<StateItem, 'group'>) =>
    items.push({ ...item, group: 'account' })
  const server = (item: Omit<StateItem, 'group'>) =>
    items.push({ ...item, group: 'server' })

  const waiting =
    (requests?.codes.length ?? 0) + (requests?.approvals.length ?? 0)
  account({
    id: 'sign-in-requests',
    title: t('securityPage.rows.requests', { ns: 'settings' }),
    state: t('requests.summary', { ns: 'signIn', count: waiting }),
    tone: waiting > 0 ? 'warn' : 'ok',
    info: t('requests.warning', { ns: 'signIn' }),
    action: t(
      waiting > 0 ? 'securityPage.rows.review' : 'securityPage.rows.view',
      { ns: 'settings' },
    ),
    dialog: {
      body: (
        <SignInRequestsList
          codes={requests?.codes ?? []}
          approvals={requests?.approvals ?? []}
        />
      ),
    },
  })

  const protectedByTwo = twoFactor.enabled || passkeys.length > 0
  account({
    id: 'two-factor-status',
    title: t('ways.twoFactor', { ns: 'loginLinks' }),
    state: protectedByTwo
      ? t(twoFactor.enabled ? 'ways.on' : 'ways.off', { ns: 'loginLinks' })
      : t('securityPage.banner.title', { ns: 'settings' }),
    tone: twoFactor.enabled ? 'ok' : protectedByTwo ? 'neutral' : 'warn',
    info: t('login.secondFactorHint', { ns: 'inlineSettings' }),
    action: t(
      twoFactor.enabled ? 'login.manageTwoFactor' : 'login.setUpTwoFactor',
      { ns: 'inlineSettings' },
    ),
    link: <Link to="/settings/account" hash="two-factor" />,
  })
  account({
    id: 'passkey-status',
    title: t('ways.passkeys', { ns: 'loginLinks' }),
    state: t('ways.registered', { ns: 'loginLinks', count: passkeys.length }),
    tone: passkeys.length > 0 ? 'ok' : 'neutral',
    action: t(
      passkeys.length > 0 ? 'login.managePasskeys' : 'login.addPasskey',
      { ns: 'inlineSettings' },
    ),
    link: <Link to="/settings/account" hash={ACCOUNT_PASSKEYS_ANCHOR} />,
  })

  if (recovery) {
    const gaps = recovery.paths.filter((p) => p.state !== 'ok').length
    account({
      id: 'account-recovery',
      title: t('title', { ns: 'accountRecovery' }),
      state:
        gaps === 0
          ? t(`level.${recovery.level}`, { ns: 'accountRecovery' })
          : t('securityPage.rows.recoveryState', {
              ns: 'settings',
              level: t(`level.${recovery.level}`, { ns: 'accountRecovery' }),
              count: gaps,
            }),
      tone:
        recovery.level === 'safe'
          ? 'ok'
          : recovery.level === 'exposed'
            ? 'danger'
            : 'warn',
      info: t('description', {
        ns: 'accountRecovery',
        email: recovery.email || t('noEmail', { ns: 'accountRecovery' }),
      }),
      action: t(
        recovery.level === 'safe'
          ? 'securityPage.rows.view'
          : 'securityPage.rows.fix',
        { ns: 'settings' },
      ),
      dialog: { body: <AccountRecoveryCard />, size: 'lg' },
    })
  }

  account({
    id: 'sessions',
    title: t('session.title', { ns: 'inlineSettings' }),
    state: t('securityPage.sections.sessionSummary', {
      ns: 'settingsSections',
      username: session.username,
      until: formatAbsolute(session.expires_at),
    }),
    tone: 'ok',
    info: t('session.hint', { ns: 'inlineSettings' }),
    action: t('session.manage', { ns: 'inlineSettings' }),
    link: <Link to="/settings/account" hash="sessions" />,
  })
  account({
    id: 'trusted-devices',
    title: t('devices.title', { ns: 'signIn' }),
    state: t('devices.summary', { ns: 'signIn', count: devices?.length ?? 0 }),
    tone: 'neutral',
    info: t('devices.description', { ns: 'signIn' }),
    action: t('securityPage.rows.manageBrowsers', { ns: 'settings' }),
    dialog: { body: <TrustedDevicesList /> },
  })
  account({
    id: 'account',
    title: t('ways.password', { ns: 'loginLinks' }),
    state: t('securityPage.rows.passwordState', { ns: 'settings' }),
    tone: 'neutral',
    action: t('ways.passwordStatus', { ns: 'loginLinks' }),
    link: <Link to="/settings/account" hash={ACCOUNT_PASSWORD_ANCHOR} />,
  })

  if (codeLogin) {
    const toggle = (key: 'admins' | 'others', title: string) => (
      <Switch
        checked={codeLogin[key]}
        disabled={!isRoot || updateCodeLogin.isPending}
        aria-label={title}
        onCheckedChange={(next) => {
          updateCodeLogin.mutate(
            { [key]: next },
            {
              onSuccess: () =>
                toast.add({
                  title: t('settings.saved', { ns: 'signIn' }),
                  type: 'success',
                }),
              onError: (e) =>
                toast.add({
                  title:
                    e.message || t('settings.saveFailed', { ns: 'signIn' }),
                  type: 'error',
                }),
            },
          )
        }}
      />
    )
    const onOff = (on: boolean) =>
      t(on ? 'login.on' : 'login.off', { ns: 'inlineSettings' })
    const admins = t('securityPage.rows.codeAdmins', { ns: 'settings' })
    const others = t('securityPage.rows.codeOthers', { ns: 'settings' })
    server({
      id: 'code-login',
      title: admins,
      state: onOff(codeLogin.admins),
      tone: 'neutral',
      info: `${t('settings.description', { ns: 'signIn' })} ${t('settings.adminsHint', { ns: 'signIn' })}`,
      control: toggle('admins', admins),
    })
    server({
      id: 'code-login-others',
      title: others,
      state: onOff(codeLogin.others),
      tone: 'neutral',
      info: t('settings.description', { ns: 'signIn' }),
      control: toggle('others', others),
    })
    server({
      id: 'device-approval',
      title: t('settings.approvalTitle', { ns: 'signIn' }),
      state: t(
        codeLogin.new_device_approval
          ? 'settings.approvalOn'
          : 'settings.approvalOff',
        { ns: 'signIn' },
      ),
      tone: codeLogin.new_device_approval ? 'ok' : 'neutral',
    })
  }

  const changed = limits?.filter((s) => s.source !== 'default').length ?? 0
  server({
    id: 'login-protection',
    title: t('securityPage.loginProtection.title', { ns: 'settings' }),
    state:
      changed > 0
        ? t('securityPage.rows.limitsChanged', {
            ns: 'settings',
            count: changed,
          })
        : t('securityPage.rows.limitsDefault', { ns: 'settings' }),
    tone: 'ok',
    info: t('securityPage.loginProtection.body', { ns: 'settings' }),
    action: t(
      isRoot ? 'securityPage.rows.editLimits' : 'securityPage.rows.viewLimits',
      { ns: 'settings' },
    ),
    dialog: { body: <LoginProtectionSettings />, size: 'lg' },
  })

  const linksOn =
    linkSettings?.find((s) => s.key === LOGIN_LINK_ENABLED_KEY)?.value !== false
  server({
    id: 'sign-in-access',
    title: t('securityPage.rows.loginLinks', { ns: 'settings' }),
    state: !isRoot
      ? t('settings.adminOnly', { ns: 'loginLinks' })
      : linksOn
        ? t('settings.summaryOn', {
            ns: 'loginLinks',
            count: links?.length ?? 0,
          })
        : t('settings.summaryOff', { ns: 'loginLinks' }),
    tone: isRoot && linksOn ? 'ok' : 'neutral',
    info: t('settings.description', { ns: 'loginLinks' }),
    ...(isRoot
      ? {
          action: t('settings.create', { ns: 'loginLinks' }),
          dialog: { body: <LoginLinkControls />, size: 'lg' as const },
        }
      : {}),
  })
  server({
    id: 'other-ways',
    title: t('ways.oauth', { ns: 'loginLinks' }),
    state:
      providers === undefined
        ? t('ways.unknown', { ns: 'loginLinks' })
        : t('ways.providers', { ns: 'loginLinks', count: providers }),
    tone: providers ? 'ok' : 'neutral',
    action: t('login.manageProviders', { ns: 'inlineSettings' }),
    link: <Link to="/settings/oauth" />,
  })
  server({
    id: 'sso',
    title: t('ways.sso', { ns: 'loginLinks' }),
    state: t('ways.ssoStatus', { ns: 'loginLinks' }),
    tone: 'neutral',
    action: t('securityPage.rows.manageSso', { ns: 'settings' }),
    link: <Link to="/settings/sso" />,
  })
  server({
    id: 'api-tokens',
    title: t('ways.tokens', { ns: 'loginLinks' }),
    state: t('ways.tokensStatus', { ns: 'loginLinks' }),
    tone: 'neutral',
    action: t('securityPage.rows.manageTokens', { ns: 'settings' }),
    link: <Link to="/settings/tokens" />,
  })
  server({
    id: 'cli-sign-in',
    title: t('ways.cli', { ns: 'loginLinks' }),
    state: t('ways.cliStatus', { ns: 'loginLinks' }),
    tone: 'neutral',
    action: t('securityPage.rows.pairCli', { ns: 'settings' }),
    link: <Link to="/settings/cli-access" />,
  })

  if (pairings && pairings.length > 0) {
    server({
      id: 'pending-pairings',
      title: t('pendingPairings.title', { ns: 'settings' }),
      state: t('securityPage.sections.pairingsSummary', {
        ns: 'settingsSections',
        count: pairings.length,
      }),
      tone: 'neutral',
      info: t('pendingPairings.description', { ns: 'settings' }),
      action: t('securityPage.rows.review', { ns: 'settings' }),
      dialog: { body: <PendingPairingsCard /> },
    })
  }

  if (engine) {
    server({
      id: 'auth-engine',
      title: t('authEngine.title', { ns: 'settings' }),
      state: t('securityPage.sections.authEngineSummary', {
        ns: 'settingsSections',
        count: [engine.totp, engine.passkeys, engine.oauth].filter(Boolean)
          .length,
      }),
      tone: 'ok',
      action: t('securityPage.rows.viewDetails', { ns: 'settings' }),
      dialog: { body: <AuthEngineCard /> },
    })
  }

  if (guard) {
    const mode = t(`dockerGuard.modes.${guard.effective}.label`, {
      ns: 'settings',
    })
    const note = guard.restart_required
      ? t('dockerGuard.restartRequired', { ns: 'settings' })
      : guard.ready_to_enforce
        ? t('securityPage.rows.guardReady', { ns: 'settings' })
        : null
    server({
      id: 'docker-guard',
      title: t('dockerGuard.title', { ns: 'settings' }),
      state: note ? `${mode}. ${note}` : mode,
      tone:
        note || guard.effective === 'off'
          ? 'warn'
          : guard.effective === 'enforce'
            ? 'ok'
            : 'neutral',
      info: t('dockerGuard.description', { ns: 'settings' }),
      action: t('securityPage.rows.changeMode', { ns: 'settings' }),
      dialog: { body: <DockerGuardCard />, size: 'lg' },
    })
  }

  if (access) {
    const gone = access.rebound.some((b) => b.stale)
    server({
      id: 'private-access',
      title: t('title', { ns: 'privateAccess' }),
      state: gone
        ? t('stale', { ns: 'privateAccess' })
        : t('publicNow', {
            ns: 'privateAccess',
            count: access.public.length,
          }),
      tone: gone ? 'warn' : 'neutral',
      logo: (
        <span className="flex items-center gap-1">
          <BrandTile name="tailscale" label={TAILSCALE} size="xs" />
          <BrandTile name="wireguard" label={WIREGUARD} size="xs" />
        </span>
      ),
      info: t('description', { ns: 'privateAccess' }),
      action: t('securityPage.rows.configure', { ns: 'settings' }),
      dialog: { body: <PrivateAccessCard />, size: 'lg' },
    })
  }

  if (isRoot) {
    server({
      id: 'stale-secrets',
      title: t('stale.title', { ns: 'secretRotation' }),
      state: stale
        ? t('securityPage.rows.staleCount', {
            ns: 'settings',
            count: stale.total,
          })
        : t('ways.unknown', { ns: 'loginLinks' }),
      tone: !stale ? 'neutral' : stale.total > 0 ? 'warn' : 'ok',
      action: t('securityPage.rows.review', { ns: 'settings' }),
      dialog: { body: <StaleSecretsCard />, size: 'lg' },
    })
  }

  return items
}

// ref: d7e26ad9b230
