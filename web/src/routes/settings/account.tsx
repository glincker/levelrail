import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { sessionQueryOptions } from '../../queries/security'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { PasswordRow } from '../../components/ChangePasswordCard'
import { TwoFactorRow } from '../../components/security/TwoFactorCard'
import { PasskeysRow } from '../../components/PasskeysCard'
import { ProfileCard } from '../../components/account/ProfileCard'
import { AccountSessionsCard } from '../../components/account/AccountSessionsCard'
import { LinkedProvidersRow } from '../../components/account/AccountConnectionsCards'
import { MyTokensCard } from '../../components/account/MyTokensCard'
import { MyAccessCard } from '../../components/account/MyAccessCard'
import { MyActivityCard } from '../../components/account/MyActivityCard'
import { PreferencesCard } from '../../components/account/PreferencesCard'
import { EmailRow } from '../../components/account/EmailChangeCard'
import { DataExportCard } from '../../components/account/DataExportCard'
import { DangerZoneCard } from '../../components/account/DangerZoneCard'
import {
  ACCOUNT_PASSKEYS_ANCHOR,
  ACCOUNT_PASSWORD_ANCHOR,
} from '../../components/account/UnlinkProviderButton'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'
import { PageTemplate } from '@/components/shell/PageTemplate'

// ChangePasswordCard.tsx is its own file so autoCodeSplitting keeps zod out of
// the always-loaded main bundle.
export const Route = createFileRoute('/settings/account')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(sessionQueryOptions()),
      queryClient.ensureQueryData(twoFactorStatusQueryOptions()),
      queryClient.ensureQueryData(passkeysQueryOptions()),
    ]),
  component: AccountSettingsPage,
  pendingComponent: AccountSettingsSkeleton,
})

function AccountSettingsSkeleton() {
  return (
    <div className="mx-auto w-full max-w-[60rem] space-y-4" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton rows={4} rowVariant="status" />
      <SettingsCardSkeleton rows={4} />
      <SettingsCardSkeleton rows={3} rowVariant="list" />
    </div>
  )
}

function AccountSettingsPage() {
  const { t } = useTranslation('settings')
  return (
    <PageTemplate
      title={t('accountPage.title')}
      width="medium"
      banner={<ProfileCard />}
    >
      <div className="space-y-4 [--glinr-card-pad:--spacing(4)]">
        <Card>
          <CardHeader>
            <CardTitle>{t('accountPage.signIn.title')}</CardTitle>
          </CardHeader>
          <CardContent className="divide-y divide-border">
            <EmailRow />
            <PasswordRow id={ACCOUNT_PASSWORD_ANCHOR} />
            <TwoFactorRow id="two-factor" />
            <PasskeysRow id={ACCOUNT_PASSKEYS_ANCHOR} />
            <LinkedProvidersRow />
          </CardContent>
        </Card>
        <PreferencesCard />
        <div id="sessions">
          <AccountSessionsCard />
        </div>
        <MyTokensCard />
        <MyAccessCard />
        <MyActivityCard />
        <DataExportCard />
        <DangerZoneCard />
      </div>
    </PageTemplate>
  )
}
