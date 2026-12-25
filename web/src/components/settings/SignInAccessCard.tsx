import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  KeyGlassIcon,
  LinkGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { Input } from '@/components/ui/input'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  ACCOUNT_PASSKEYS_ANCHOR,
  ACCOUNT_PASSWORD_ANCHOR,
} from '../account/UnlinkProviderButton'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  useLoginLinks,
  useMintLoginLink,
  useRevokeLoginLink,
} from '../../queries/loginLinks'
import { oauthSettingsQueryOptions } from '../../queries/oauth'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import { RuntimeSettingRow } from './RuntimeSettingRow'
import { serverUrl, useServerBase } from '../../lib/serverAddress'

const ENABLED_KEY = 'auth.login_link_enabled'
const TTL_KEY = 'auth.login_link_ttl_seconds'

/** SignInAccessCard manages one-time login links and lists the other ways into this instance. */
export function SignInAccessCard() {
  const { t } = useTranslation('loginLinks')
  const isRoot = useIsRoot()
  return (
    <>
      {isRoot ? (
        <LoginLinkControls />
      ) : (
        <SettingsSection
          id="sign-in-access"
          icon={<LinkGlassIcon size="1.4em" aria-hidden="true" />}
          title={t('settings.title')}
          description={t('settings.description')}
          summary={t('settings.adminOnly')}
          keywords={t('settings.keywords')}
        >
          <p className="text-sm text-muted-foreground">
            {t('settings.adminOnly')}
          </p>
        </SettingsSection>
      )}
      <OtherWaysCard isRoot={isRoot} />
    </>
  )
}

function LoginLinkControls() {
  const { t } = useTranslation('loginLinks')
  const userId = useId()
  const [user, setUser] = useState('')
  const runtime = useRuntimeSettings([ENABLED_KEY, TTL_KEY])
  const links = useLoginLinks(true)
  const mint = useMintLoginLink()
  const revoke = useRevokeLoginLink()
  const { copied, copy } = useCopyToClipboard()
  const settings = runtime.data?.settings ?? []
  const enabled = settings.find((s) => s.key === ENABLED_KEY)?.value !== false
  const { base } = useServerBase()
  // A server with no public address answers with a path only.
  const url = mint.data ? serverUrl(base, mint.data.url) : ''

  return (
    <SettingsSection
      id="sign-in-access"
      icon={<LinkGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('settings.title')}
      description={t('settings.description')}
      summary={
        enabled
          ? t('settings.summaryOn', { count: links.data?.length ?? 0 })
          : t('settings.summaryOff')
      }
      keywords={t('settings.keywords')}
    >
      <div className="space-y-4">
        <SettingRows>
          {settings.map((setting) => (
            <RuntimeSettingRow key={setting.key} setting={setting} canEdit />
          ))}
          <SettingRow
            title={t('settings.createTitle')}
            description={t('settings.createHelp')}
          >
            <form
              className="flex flex-wrap gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                const who = user.trim()
                mint.mutate(who ? { user: who } : {})
              }}
            >
              <label htmlFor={userId} className="sr-only">
                {t('settings.userLabel')}
              </label>
              <Input
                id={userId}
                value={user}
                onChange={(event) => {
                  setUser(event.target.value)
                }}
                placeholder={t('settings.userPlaceholder')}
                autoComplete="off"
                className="w-64 max-w-full"
              />
              <Button type="submit" disabled={!enabled || mint.isPending}>
                {t('settings.create')}
              </Button>
            </form>
          </SettingRow>
        </SettingRows>

        {mint.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{mint.error.message}</AlertDescription>
          </Alert>
        ) : null}

        {mint.data ? (
          <div className="space-y-2" role="status">
            <p className="text-sm text-foreground">
              {t('settings.created', {
                email: mint.data.email,
                time: formatAbsolute(mint.data.expires_at),
              })}
            </p>
            <div className="flex gap-2">
              <Input
                readOnly
                value={url}
                aria-label={t('settings.linkLabel')}
                className="font-mono text-xs"
              />
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  copy(url)
                }}
              >
                <CopyGlassIcon size="1.4em" aria-hidden="true" />
                {copied ? t('settings.copied') : t('settings.copy')}
              </Button>
            </div>
            {mint.data.insecure ? (
              <Alert>
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{t('settings.insecure')}</AlertDescription>
              </Alert>
            ) : null}
          </div>
        ) : null}

        <div className="space-y-2">
          <h3 className="text-sm font-medium text-foreground">
            {t('settings.outstanding')}
          </h3>
          {links.isError ? (
            <p className="text-sm text-destructive">{links.error.message}</p>
          ) : null}
          {links.data?.length === 0 ? (
            <EmptyState
              compact
              icon={<LinkGlassIcon className="size-5" />}
              title={t('settings.none')}
            />
          ) : null}
          <ul className="divide-y divide-border">
            {links.data?.map((link) => (
              <li
                key={link.id}
                className="flex flex-wrap items-center justify-between gap-2 py-2"
              >
                <span className="text-sm break-all text-foreground">
                  {t('settings.row', {
                    email: link.email,
                    time: formatAbsolute(link.expires_at),
                  })}
                  {link.minted_on_host ? (
                    <span className="block text-muted-foreground">
                      {link.host_user
                        ? t('settings.hostMinterUser', { user: link.host_user })
                        : t('settings.hostMinter')}
                    </span>
                  ) : null}
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={revoke.isPending}
                  onClick={() => {
                    revoke.mutate(link.id)
                  }}
                >
                  {t('settings.revoke')}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      </div>
    </SettingsSection>
  )
}

function Way({
  title,
  status,
  to,
  hash,
}: {
  title: string
  status: string
  to:
    | '/settings/account'
    | '/settings/sso'
    | '/settings/oauth'
    | '/settings/tokens'
    | '/settings/cli-access'
  hash?: string
}) {
  const { t } = useTranslation('loginLinks')
  return (
    <SettingRow title={title} description={status}>
      <Link
        to={to}
        hash={hash}
        className={buttonVariants({ variant: 'outline', size: 'sm' })}
        aria-label={t('ways.manageNamed', { name: title })}
      >
        {t('ways.manage')}
      </Link>
    </SettingRow>
  )
}

function OtherWaysCard({ isRoot }: { isRoot: boolean }) {
  const { t } = useTranslation('loginLinks')
  const passkeys = useQuery(passkeysQueryOptions())
  const twoFactor = useQuery(twoFactorStatusQueryOptions())
  const oauth = useQuery({
    ...oauthSettingsQueryOptions(),
    enabled: isRoot,
    retry: false,
  })
  const providers = oauth.data?.filter((p) => p.enabled).length

  return (
    <SettingsSection
      id="other-ways"
      icon={<KeyGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('ways.title')}
      description={t('ways.description')}
      summary={t('ways.summary')}
      keywords={t('ways.keywords')}
    >
      <SettingRows>
        <Way
          title={t('ways.password')}
          status={t('ways.passwordStatus')}
          to="/settings/account"
          hash={ACCOUNT_PASSWORD_ANCHOR}
        />
        <Way
          title={t('ways.passkeys')}
          status={
            passkeys.data
              ? t('ways.registered', { count: passkeys.data.length })
              : t('ways.unknown')
          }
          to="/settings/account"
          hash={ACCOUNT_PASSKEYS_ANCHOR}
        />
        <Way
          title={t('ways.twoFactor')}
          status={
            twoFactor.data
              ? t(twoFactor.data.enabled ? 'ways.on' : 'ways.off')
              : t('ways.unknown')
          }
          to="/settings/account"
          hash="two-factor"
        />
        <Way
          title={t('ways.sessions')}
          status={t('ways.sessionsStatus')}
          to="/settings/account"
          hash="sessions"
        />
        <Way
          title={t('ways.oauth')}
          status={
            providers === undefined
              ? t('ways.unknown')
              : t('ways.providers', { count: providers })
          }
          to="/settings/oauth"
        />
        <Way
          title={t('ways.sso')}
          status={t('ways.ssoStatus')}
          to="/settings/sso"
        />
        <Way
          title={t('ways.tokens')}
          status={t('ways.tokensStatus')}
          to="/settings/tokens"
        />
        <Way
          title={t('ways.cli')}
          status={t('ways.cliStatus')}
          to="/settings/cli-access"
        />
      </SettingRows>
    </SettingsSection>
  )
}

// ref: b3e706ff5dc3
