import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { sessionQueryOptions } from '../../queries/security'
import { loadSignInMethods } from '../../components/account/loadSignInMethods'
import { UserAccountRequiredCard } from '../../components/account/UserAccountRequiredCard'
import { AccountHero } from '../../components/account/AccountHero'
import { SignInSecurityCard } from '../../components/account/SignInSecurityCard'
import { LinkedAccountsCard } from '../../components/account/LinkedAccountsCard'
import { parseLinkSearch } from '../../queries/accountSelf'
import { AccountSessionsCard } from '../../components/account/AccountSessionsCard'
import { StaySignedInCard } from '../../components/account/StaySignedInCard'
import { MyTokensCard } from '../../components/account/MyTokensCard'
import { MyAccessCard } from '../../components/account/MyAccessCard'
import { SecretLinksCard } from '../../components/account/SecretLinksCard'
import { MyActivityCard } from '../../components/account/MyActivityCard'
import { PreferencesCard } from '../../components/account/PreferencesCard'
import { GuidedSetupCard } from '../../components/account/GuidedSetupCard'
import { DataExportCard } from '../../components/account/DataExportCard'
import { DangerZoneCard } from '../../components/account/DangerZoneCard'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { SettingsCardSkeleton } from '../../components/settings/SettingsSkeletons'
import { PageTemplate } from '@/components/shell/PageTemplate'

const COLUMNS =
  'grid grid-cols-1 items-start gap-4 @min-[58rem]/page:grid-cols-[minmax(0,1.85fr)_minmax(0,1fr)]'
const STACK = 'flex min-w-0 flex-col gap-4'
// Pins to the top when the window fits the rail. Otherwise its end stays clear of the floating guide and chat buttons.
const RAIL =
  '@min-[58rem]/page:sticky @min-[58rem]/page:bottom-36 @min-[58rem]/page:self-end @min-[58rem]/page:[@media(min-height:65rem)]:top-(--glinr-aside-top) @min-[58rem]/page:[@media(min-height:65rem)]:bottom-auto @min-[58rem]/page:[@media(min-height:65rem)]:self-start'

// ChangePasswordCard.tsx is its own file so autoCodeSplitting keeps zod out of
// the always-loaded main bundle.
export const Route = createFileRoute('/settings/account')({
  loader: async ({ context: { queryClient } }) => {
    await queryClient.ensureQueryData(sessionQueryOptions())
    return loadSignInMethods(queryClient)
  },
  validateSearch: parseLinkSearch,
  component: AccountSettingsPage,
  pendingComponent: AccountSettingsSkeleton,
})

function AccountSettingsSkeleton() {
  return (
    <div
      className="@container/page mx-auto w-full max-w-(--glinr-content-max) space-y-4"
      aria-hidden="true"
    >
      <Card>
        <CardContent className="flex items-center gap-4">
          <Skeleton className="size-22 shrink-0 rounded-full" />
          <div className="space-y-2">
            <Skeleton className="h-6 w-40" />
            <Skeleton className="h-4 w-56" />
          </div>
        </CardContent>
      </Card>
      <div className={COLUMNS}>
        <div className={STACK}>
          <SettingsCardSkeleton rows={5} rowVariant="status" />
          <SettingsCardSkeleton rows={4} rowVariant="list" />
        </div>
        <div className={STACK}>
          <SettingsCardSkeleton rows={4} />
          <SettingsCardSkeleton rows={2} rowVariant="list" />
        </div>
      </div>
    </div>
  )
}

function AccountSettingsPage() {
  const { t } = useTranslation('settings')
  const search = Route.useSearch()
  const { userAccountRequired } = Route.useLoaderData()
  const navigate = useNavigate()
  return (
    <PageTemplate
      title={t('accountPage.title')}
      className="gap-4 [--glinr-card-pad:--spacing(4)]"
      banner={<AccountHero />}
    >
      <div className={COLUMNS}>
        <div className={STACK}>
          {userAccountRequired ? (
            <UserAccountRequiredCard />
          ) : (
            <SignInSecurityCard />
          )}
          <LinkedAccountsCard
            search={search}
            onResultSeen={() => {
              void navigate({
                to: '/settings/account',
                search: {},
                hash: window.location.hash.replace(/^#/, ''),
                replace: true,
              })
            }}
          />
          <StaySignedInCard />
          <div id="sessions" className="scroll-mt-24">
            <AccountSessionsCard />
          </div>
          <MyTokensCard />
          <SecretLinksCard />
          <MyActivityCard />
        </div>
        <aside
          aria-label={t('accountPage.railLabel')}
          className={`${STACK} ${RAIL}`}
        >
          <PreferencesCard />
          <MyAccessCard />
          <GuidedSetupCard />
          <DataExportCard />
          <DangerZoneCard />
        </aside>
      </div>
    </PageTemplate>
  )
}
