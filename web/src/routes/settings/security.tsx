import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { sessionQueryOptions } from '../../queries/security'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { CheckFix } from '../../components/fixit/FixAction'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'
import { SecurityPageShell } from '../../components/settings/SecurityPageShell'
import { StateBoard } from '../../components/settingsKit/StateBoard'
import {
  SECURITY_GROUPS,
  useSecurityItems,
} from '../../components/security/useSecurityItems'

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
      <SettingsCardSkeleton description={false} rows={4} rowVariant="line" />
      <SettingsCardSkeleton description={false} rows={4} rowVariant="line" />
    </div>
  )
}

function SecuritySettingsPage() {
  const { t } = useTranslation('settings')
  const items = useSecurityItems()

  return (
    <SecurityPageShell>
      <div className="space-y-3">
        <CheckFix checkId="dashboard_url_https" />
        <StateBoard
          items={items}
          groups={SECURITY_GROUPS.map((id) => ({
            id,
            title: t(`securityPage.parts.${id}`),
          }))}
        />
      </div>
    </SecurityPageShell>
  )
}
