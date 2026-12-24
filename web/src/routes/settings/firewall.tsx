import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { firewallRuleListQueryOptions } from '../../queries/firewallRules'
import { useHostFirewall } from '../../queries/hostFirewall'
import {
  systemDoctorQueryOptions,
  useSystemDoctor,
} from '../../queries/systemDoctor'
import { ProtectionLine } from '@/components/reach/ProtectionLine'
import { ExposureCard } from '@/components/exposure/ExposureCard'
import {
  HostFirewallCard,
  WebFirewallLink,
} from '@/components/HostFirewallCard'
import { FirewallHero } from '@/components/hostfirewall/FirewallHero'
import { firewallState } from '@/components/hostfirewall/firewallState'
import { LiveStatusCard } from '@/components/hostfirewall/LiveStatusCard'
import { NextActionCard } from '@/components/hostfirewall/NextActionCard'
import { RulesCard } from '@/components/hostfirewall/RulesCard'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { RailLayout } from '@/components/shell/RailLayout'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'

// Settings-level, not tied to one app: a firewall rule is host-wide, the
// same "account/platform scope, not routes/apps/" reasoning
// registry-credentials.tsx's own doc comment gives for its resource.
export const Route = createFileRoute('/settings/firewall')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(firewallRuleListQueryOptions()),
      queryClient.ensureQueryData(systemDoctorQueryOptions()),
    ]),
  component: FirewallPage,
  pendingComponent: FirewallPending,
})

function FirewallPage() {
  const { t } = useTranslation('settings')
  const { data: doctor } = useSystemDoctor()
  const host = useHostFirewall()
  const check = doctor.checks?.find((c) => c.code === 'firewall')
  const noTool = firewallState(host.data) === 'unknown' && !!host.data

  return (
    <PageTemplate
      title={t('firewallPage.title')}
      className="gap-4 [--glinr-card-pad:--spacing(4)]"
      banner={<FirewallHero />}
    >
      <ProtectionLine />
      <RailLayout
        railLabel={t('firewallPage.railLabel')}
        rail={
          <>
            <HostFirewallCard />
            {check ? <LiveStatusCard check={check} quiet={noTool} /> : null}
            <WebFirewallLink />
          </>
        }
      >
        <NextActionCard check={check} />
        <div id="rules" className="scroll-mt-24">
          <RulesCard />
        </div>
        <div id="published" className="scroll-mt-24">
          <ExposureCard />
        </div>
      </RailLayout>
    </PageTemplate>
  )
}

function FirewallPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="firewall" />
      <TableSkeleton columnCount={7} />
    </div>
  )
}
