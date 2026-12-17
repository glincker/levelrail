import { Link, createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import {
  KeyGlassIcon,
  ShieldCheckGlassIcon,
  UserGlassIcon,
} from '@thesvg/ui-react'
import { sessionQueryOptions, useSession } from '../../queries/security'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  twoFactorStatusQueryOptions,
  useTwoFactorStatus,
} from '../../queries/twoFactor'
import { passkeysQueryOptions, usePasskeys } from '../../queries/passkeys'
import { CheckFix } from '../../components/fixit/FixAction'
import { AuthEngineCard } from '../../components/AuthEngineCard'
import { DockerGuardCard } from '../../components/DockerGuardCard'
import { PrivateAccessCard } from '../../components/settings/PrivateAccessCard'
import { PendingPairingsCard } from '../../components/settings/PendingPairingsCard'
import { SignInSecurityCards } from '../../components/SignInSecurityCards'
import { SignInAccessCard } from '../../components/settings/SignInAccessCard'
import { buttonVariants } from '@/components/ui/button'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'
import { SecurityPageShell } from '../../components/settings/SecurityPageShell'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'

// Loader-primed the same way routes/settings/tokens.tsx primes
// tokenListQueryOptions: the component below only ever reads that warm
// cache via useSuspenseQuery, never fetches data in its own body (no
// data fetching in component bodies is a project-wide rule).
export const Route = createFileRoute('/settings/security')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(sessionQueryOptions()),
      queryClient.ensureQueryData(twoFactorStatusQueryOptions()),
      queryClient.ensureQueryData(passkeysQueryOptions()),
    ]),
  component: SecuritySettingsPage,
  pendingComponent: SecuritySettingsSkeleton,
})

function SecuritySettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton rows={2} rowVariant="line" />
      <SettingsCardSkeleton rows={1} rowVariant="line" />
      <SettingsCardSkeleton description={false} rows={1} rowVariant="line" />
    </div>
  )
}

function SecuritySettingsPage() {
  const { t } = useTranslation('settings')
  const { data: session } = useSession()
  const { data: twoFactor } = useTwoFactorStatus()
  const { data: passkeys } = usePasskeys()
  const hasSecondFactor = twoFactor.enabled || passkeys.length > 0

  return (
    <SecurityPageShell>
      <SettingsPage pageKey="settings-security">
        <div className="space-y-3">
          <CheckFix checkId="dashboard_url_https" />
          <SettingsPageIndex label={t('securityPage.sections.index')} />
          <SettingsSectionList>
            <SettingsSection
              id="sessions"
              icon={<KeyGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('securityPage.session.title')}
              description={t('securityPage.session.description')}
              summary={t('securityPage.sections.sessionSummary', {
                username: session.username,
                until: formatAbsolute(session.expires_at),
              })}
              keywords={t('securityPage.sections.sessionKeywords')}
            >
              <SettingRows>
                <SettingRow
                  title={t('securityPage.session.account')}
                  description={t('securityPage.session.accountHelp')}
                >
                  <span className="text-sm font-medium text-foreground">
                    {session.username}
                  </span>
                </SettingRow>
                <SettingRow
                  title={t('securityPage.session.until')}
                  description={t('securityPage.session.untilHelp')}
                >
                  <span className="text-sm font-medium text-foreground">
                    {formatAbsolute(session.expires_at)}
                  </span>
                </SettingRow>
              </SettingRows>
            </SettingsSection>

            <SettingsSection
              id="account"
              icon={<UserGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('securityPage.account.title')}
              description={t('securityPage.account.description')}
              keywords={t('securityPage.sections.accountKeywords')}
            >
              <Link
                to="/settings/account"
                className={buttonVariants({ variant: 'outline', size: 'sm' })}
              >
                {t('securityPage.account.open')}
              </Link>
            </SettingsSection>

            {/* Imported cards keep their own headers; the anchor makes #deep links work. */}
            <div id="sign-in-access" className="scroll-mt-28">
              <SignInAccessCard />
            </div>

            <SignInSecurityCards />

            <div id="pending-pairings" className="scroll-mt-28">
              <PendingPairingsCard />
            </div>

            <div id="auth-engine" className="scroll-mt-28">
              <AuthEngineCard />
            </div>

            <div id="docker-guard" className="scroll-mt-28">
              <DockerGuardCard />
            </div>

            <div id="private-access" className="scroll-mt-28">
              <PrivateAccessCard />
            </div>

            <SettingsSection
              id="login-protection"
              icon={
                <ShieldCheckGlassIcon
                  size="1.4em"
                  aria-hidden="true"
                  className="text-muted-foreground"
                />
              }
              title={t('securityPage.loginProtection.title')}
              summary={
                hasSecondFactor
                  ? t('securityPage.sections.loginProtected')
                  : t('securityPage.sections.loginOpen')
              }
              keywords={t('securityPage.sections.loginKeywords')}
            >
              <p className="text-sm text-muted-foreground">
                {t('securityPage.loginProtection.body')}
              </p>
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </SecurityPageShell>
  )
}
