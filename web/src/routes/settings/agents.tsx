import { createFileRoute } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import {
  BotGlassIcon,
  KeyGlassIcon,
  PlugGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { useQuery } from '@tanstack/react-query'
import { tokenListQueryOptions } from '../../queries/tokens'
import { useBrand } from '../../hooks/useBrand'
import { AgentIdentitiesCard } from '../../components/agents/AgentIdentitiesCard'
import { AgentConnectCard } from '../../components/agents/AgentConnectCard'
import { AgentSignInRequestsCard } from '../../components/agents/AgentSignInRequestsCard'
import { CreateAgentTokenDialog } from '../../components/agents/CreateAgentTokenDialog'
import { AgentTokensCard } from '../../components/agents/AgentTokensCard'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { agentIdentityListQueryOptions } from '../../queries/agentIdentities'
import { useAgentSignInRequests } from '../../queries/agentSignIn'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import { useServerBase } from '../../lib/serverAddress'

export const Route = createFileRoute('/settings/agents')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(tokenListQueryOptions()),
  component: AgentsPage,
  pendingComponent: AgentsPending,
})

function AgentsPage() {
  const { base } = useServerBase()
  const { t } = useTranslation([
    'settings',
    'agentIdentities',
    'settingsSections',
  ])
  const { data: tokens } = useSuspenseQuery(tokenListQueryOptions())
  const brand = useBrand()
  const signIn = useAgentSignInRequests()
  const identities = useQuery(agentIdentityListQueryOptions())
  const cli = brand.CLIBinaryName ?? `${brand.BinaryName}-cli`
  const waiting = signIn.data?.length ?? 0
  const agentTokenCount = tokens.filter((tok) => tok.agent).length
  return (
    <PageTemplate
      icon={<PlugGlassIcon size="1.4em" />}
      title={t('agentsPage.title')}
      description={t('agentsPage.description')}
    >
      <SettingsPage pageKey="settings-agents">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('agentsPage.sections.index', { ns: 'settingsSections' })}
          />
          <SettingsSectionList>
            {waiting > 0 ? (
              <SettingsSection
                id="sign-in"
                icon={<TerminalGlassIcon size="1.4em" />}
                title={t('signIn.waitingTitle', {
                  ns: 'agentIdentities',
                  count: waiting,
                })}
                description={t('signIn.waitingDescription', {
                  ns: 'agentIdentities',
                })}
                summary={t('agentsPage.sections.signIn.summary', {
                  ns: 'settingsSections',
                  count: waiting,
                })}
                attention={{
                  label: t('agentsPage.sections.signIn.summary', {
                    ns: 'settingsSections',
                    count: waiting,
                  }),
                }}
              >
                <AgentSignInRequestsCard embedded />
              </SettingsSection>
            ) : null}
            <SettingsSection
              id="identities"
              icon={<BotGlassIcon size="1.4em" />}
              title={t('card.title', { ns: 'agentIdentities' })}
              description={t('card.description', { ns: 'agentIdentities' })}
              summary={t('agentsPage.sections.identities.summary', {
                ns: 'settingsSections',
                count: identities.data?.agents.length ?? 0,
              })}
              keywords="agent identity enrol owner"
            >
              <AgentIdentitiesCard
                embedded
                tokens={tokens}
                cli={cli}
                apiURL={base}
              />
            </SettingsSection>
            <SettingsSection
              id="connect"
              icon={<PlugGlassIcon size="1.4em" />}
              title={t('agentsPage.connector.title')}
              description={t('agentsPage.connector.description')}
              summary={t('agentsPage.sections.connect.summary', {
                ns: 'settingsSections',
              })}
              keywords="mcp client snippet claude cursor"
            >
              <AgentConnectCard
                embedded
                serverKey={brand.ShortName.toLowerCase()}
                binary={`${brand.BinaryName}-mcp`}
                cli={cli}
                apiURL={base}
              />
            </SettingsSection>
            <SettingsSection
              id="tokens"
              icon={<KeyGlassIcon size="1.4em" />}
              title={t('agentsPage.sections.tokens.title', {
                ns: 'settingsSections',
              })}
              description={t('agentsPage.sections.tokens.description', {
                ns: 'settingsSections',
              })}
              summary={t('agentsPage.sections.tokens.summary', {
                ns: 'settingsSections',
                count: agentTokenCount,
              })}
              persistentActions
              actions={<CreateAgentTokenDialog />}
              keywords="token revoke scope audit"
            >
              <AgentTokensCard embedded tokens={tokens} />
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}

function AgentsPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="agents" />
      <TableSkeleton columnCount={6} />
    </div>
  )
}
