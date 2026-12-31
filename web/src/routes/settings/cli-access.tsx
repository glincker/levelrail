import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { tokenListQueryOptions } from '../../queries/tokens'
import { useCliTokenRows } from '../../queries/myCredentials'
import { TokenTable } from '../../components/TokenTable'
import { LoadError } from '../../components/LoadError'
import { ConnectedClientsCard } from '../../components/mcp/ConnectedClientsCard'
import { useConnectedClientsEnabled } from '../../components/mcp/useConnectedClientsEnabled'
import { EndpointsCatalogPanel } from '../../components/endpoints/EndpointsCatalogPanel'
import { CliApprovalCard } from '../../components/settings/CliApprovalCard'
import { CliServerCard } from '../../components/settings/CliServerCard'
import { ConnectClientCard } from '../../components/settings/ConnectClientCard'
import { useTranslation } from 'react-i18next'
import {
  BotGlassIcon,
  KeyGlassIcon,
  LinkGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import {
  deviceAuthRequestsQueryOptions,
  useDeviceAuthRequests,
} from '../../queries/deviceAuth'
import { DeviceAuthRequestTable } from '../../components/DeviceAuthRequestTable'
import { HelpLink } from '../../components/HelpLink'
import { ServerAddressNote } from '../../components/ServerAddressNote'
import { CommandBlock } from '@/components/ui/code-block'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { FormSection } from '@/components/ui/form-section'
import { CliInstallPicker } from '../../components/cli/CliInstallPicker'
import { defaultInstallOS } from '../../components/cli/cliPlatform'
import { CliAccessRail } from '../../components/settings/CliAccessRail'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { SettingsPanelGrid } from '../../components/settingsKit/settingsPage'
import { useInstanceIdentity } from '../../queries/instance'
import { cliSnippets } from '../../lib/cliSnippets'
import { activeClient } from '../../lib/cliCommand'
import { needsInsecureHttp } from '../../lib/appDeepLink'
import { OpenInAppButton } from '../../components/cli/OpenInAppButton'
import { useConnectInfo } from '../../queries/connectInfo'
import { useServerBase } from '../../lib/serverAddress'

interface CliAccessSearch {
  user_code?: string
}

// A plain function, not zod, matching reset-password.tsx's own reasoning:
// validateSearch runs as part of eager route matching, so pulling zod in
// here for one optional string would undo autoCodeSplitting's work.
function validateCliAccessSearch(
  search: Record<string, unknown>,
): CliAccessSearch {
  const { user_code } = search
  return typeof user_code === 'string' ? { user_code } : {}
}

// Web half of "levelrail-cli auth login --device": the CLI prints a
// user_code and polls POST /api/v1/auth/device/token, this page is
// where an operator sees that same code and approves or denies it.
// device_auth.go's VerificationURIComplete already points the CLI's
// printed link at /settings/cli-access?user_code=..., which
// validateSearch reads to highlight the matching row.
export const Route = createFileRoute('/settings/cli-access')({
  validateSearch: validateCliAccessSearch,
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(deviceAuthRequestsQueryOptions()),
  component: CliAccessPage,
  pendingComponent: CliAccessPending,
})

function CliAccessPage() {
  const { t } = useTranslation([
    'settings',
    'settingsSections',
    'endpointsCatalog',
    'attention',
    'mcpConsent',
  ])
  const { data: requests } = useDeviceAuthRequests()
  const {
    data: tokens,
    error: tokensError,
    refetch: refetchTokens,
  } = useQuery(tokenListQueryOptions())
  const tokensFailed = !tokens && Boolean(tokensError)
  const { user_code: highlightUserCode } = Route.useSearch()
  const { data: identity } = useInstanceIdentity()
  const clientsEnabled = useConnectedClientsEnabled()
  const ownTokens = (tokens ?? []).filter((tok) => !tok.agent)
  // Only the caller's own CLI tokens can be rotated: the new pairing
  // command signs in the caller, so it cannot replace someone else's.
  const { data: ownCliRows } = useCliTokenRows(true)
  const rotatableIds = useMemo(
    () => new Set((ownCliRows ?? []).map((r) => r.token.id)),
    [ownCliRows],
  )
  // The CLI runs on another machine, so it needs the lasting address.
  const { base: apiUrl } = useServerBase()
  const [installOS, setInstallOS] = useState(defaultInstallOS)
  const connectInfo = useConnectInfo()
  const connectUrl = connectInfo.data?.url ?? apiUrl
  // `connect` refuses plain http, so that address needs the explicit login flag.
  const connectCommand = needsInsecureHttp(connectUrl)
    ? `${cliSnippets.deviceLogin()} --api-url ${connectUrl} --insecure-http`
    : (connectInfo.data?.command ?? `${activeClient()} connect ${connectUrl}`)

  return (
    <PageTemplate
      icon={<TerminalGlassIcon size="1.4em" />}
      title={t('cliAccessPage.title')}
      description={t('cliAccessPage.description')}
      aside={<CliAccessRail pending={requests.length} apiUrl={apiUrl} />}
      asideLabel={t('cliAccessPage.rail.label')}
      actions={
        <HelpLink path="/cli-reference" label={t('cliAccessPage.help')} />
      }
      status={
        <Badge variant={requests.length > 0 ? 'warning' : 'muted'}>
          {t('cliAccessPage.waitingCount', { count: requests.length })}
        </Badge>
      }
      banners={
        highlightUserCode ? (
          <CliApprovalCard
            userCode={highlightUserCode}
            requests={requests}
            apiUrl={apiUrl}
          />
        ) : requests.length > 0 ? (
          <Banner
            variant="warning"
            title={t('cliAccessPage.banner.title', { count: requests.length })}
          >
            {t('cliAccessPage.banner.body')}
          </Banner>
        ) : null
      }
    >
      <SettingsPanelGrid>
        <SettingsSection
          id="requests"
          className="@4xl:col-span-2"
          icon={<TerminalGlassIcon size="1.4em" />}
          title={t('cliAccessPage.sections.requests.title', {
            ns: 'settingsSections',
          })}
          info={t('cliAccessPage.sections.requests.description', {
            ns: 'settingsSections',
          })}
          description={t('cliAccessPage.sections.requests.summary', {
            ns: 'settingsSections',
            count: requests.length,
          })}
          attention={
            requests.length > 0
              ? {
                  label: t('cliAccessPage.sections.requests.summary', {
                    ns: 'settingsSections',
                    count: requests.length,
                  }),
                }
              : undefined
          }
        >
          <div className="px-4 py-3">
            <DeviceAuthRequestTable
              requests={requests}
              highlightUserCode={highlightUserCode}
            />
          </div>
        </SettingsSection>

        {identity ? (
          <SettingsSection
            id="server"
            icon={<ServerGlassIcon size="1.4em" />}
            title={t('cliAccessPage.server.title')}
            info={t('cliAccessPage.server.body')}
            description={identity.name}
            attention={
              identity.moved
                ? { label: t('cliAccessPage.server.movedTitle') }
                : undefined
            }
          >
            <CliServerCard embedded />
          </SettingsSection>
        ) : null}

        <SettingsSection
          id="setup"
          className={identity ? undefined : '@4xl:col-span-2'}
          icon={<TerminalGlassIcon size="1.4em" />}
          title={t('cliAccessPage.setup.toggle')}
          info={t('cliAccessPage.setup.hint')}
          description={t('cliAccessPage.sections.setup.summary', {
            ns: 'settingsSections',
          })}
        >
          <div className="space-y-3 px-4 py-3">
            <FormSection
              step={1}
              title={t('cliAccessPage.steps.install.title')}
              description={t('cliAccessPage.steps.install.body')}
            >
              <CliInstallPicker selected={installOS} onSelect={setInstallOS} />
              <p className="text-xs text-muted-foreground">
                {t('cliAccessPage.steps.install.note')}
              </p>
              <p className="text-xs text-muted-foreground">
                {t('cliAccessPage.steps.install.alias')}
              </p>
            </FormSection>
            <FormSection
              step={2}
              title={t('cliAccessPage.steps.connect.title')}
              description={t('cliAccessPage.steps.connect.body')}
            >
              <CommandBlock code={connectCommand} />
              <OpenInAppButton serverUrl={connectUrl} />
              <ServerAddressNote />
            </FormSection>
          </div>
        </SettingsSection>

        <SettingsSection
          id="connect"
          className="@4xl:col-span-2"
          icon={<LinkGlassIcon size="1.4em" />}
          title={t('cliAccessPage.connect.title')}
          description={t('cliAccessPage.connect.summary')}
        >
          <ConnectClientCard />
        </SettingsSection>

        <SettingsSection
          id="tokens"
          className="@4xl:col-span-2"
          icon={<KeyGlassIcon size="1.4em" />}
          title={t('cliAccessPage.tokens.title')}
          info={t('cliAccessPage.tokens.body')}
          description={
            tokensFailed
              ? undefined
              : t('cliAccessPage.sections.tokens.summary', {
                  ns: 'settingsSections',
                  count: ownTokens.length,
                })
          }
        >
          <div className="px-4 py-3">
            {tokensFailed ? (
              <LoadError
                error={tokensError}
                onRetry={() => void refetchTokens()}
              />
            ) : (
              <TokenTable tokens={ownTokens} rotatableIds={rotatableIds} />
            )}
          </div>
        </SettingsSection>

        <SettingsSection
          id="endpoints"
          className="@4xl:col-span-2"
          icon={<LinkGlassIcon size="1.4em" />}
          title={t('title', { ns: 'endpointsCatalog' })}
          description={t('cliAccessPage.sections.endpoints.summary', {
            ns: 'settingsSections',
          })}
        >
          <EndpointsCatalogPanel embedded />
        </SettingsSection>

        {clientsEnabled ? (
          <SettingsSection
            id="clients"
            className="@4xl:col-span-2"
            icon={<BotGlassIcon size="1.4em" />}
            title={t('clients.title', { ns: 'mcpConsent' })}
            info={t('clients.body', { ns: 'mcpConsent' })}
            description={t('cliAccessPage.sections.clients.summary', {
              ns: 'settingsSections',
            })}
          >
            <ConnectedClientsCard embedded />
          </SettingsSection>
        ) : null}
      </SettingsPanelGrid>
    </PageTemplate>
  )
}

function CliAccessPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="cli-access" />
      <TableSkeleton columnCount={5} />
    </div>
  )
}
