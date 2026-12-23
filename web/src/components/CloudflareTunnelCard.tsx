import { useTranslation } from 'react-i18next'
import { NextSteps } from './cloudflareTunnel/NextSteps'
import { TunnelCheck } from './cloudflareTunnel/TunnelCheck'
import { TunnelHealth } from './cloudflareTunnel/TunnelHealth'
import { TunnelRoutes } from './cloudflareTunnel/TunnelRoutes'
import {
  tunnelState,
  useDisconnectCloudflareTunnel,
  useTunnelRoutes,
  useUpdateCloudflareTunnelSettings,
  type CloudflareTunnelSettings,
} from '../queries/cloudflareTunnel'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { extractTunnelToken } from './cloudflareTunnel/connectorCommands'
import { TunnelLogs } from './cloudflareTunnel/TunnelLogs'
import {
  HelpRow,
  TunnelBlockedNotice,
  TunnelElsewhere,
  TunnelFirewallHelp,
  TunnelServiceUrls,
} from './cloudflareTunnel/TunnelHelp'
import { TunnelSetup } from './cloudflareTunnel/TunnelSetup'
import {
  SettingsEnabledRow,
  SettingsFormActions,
  SettingsFormAlerts,
  useTokenToggleForm,
} from './SettingsCard'

// One tunnel per control plane. The token is write-only: only has_token comes back.
export function CloudflareTunnelCard({
  settings,
}: Readonly<{
  settings: CloudflareTunnelSettings
}>) {
  const { t } = useTranslation('cloudflareTunnel')
  const updateSettings = useUpdateCloudflareTunnelSettings()
  const disconnect = useDisconnectCloudflareTunnel()
  const {
    enabled,
    setEnabled,
    token,
    setToken,
    formError,
    handleSubmit,
    handleDisconnect,
    pending,
  } = useTokenToggleForm({
    settings,
    updateMutation: updateSettings,
    disconnectMutation: disconnect,
    requiredTokenMessage: t('form.tokenRequired'),
    saveSuccessTitle: t('toast.saved'),
    disconnectSuccessTitle: t('toast.disconnected'),
    enableOnFirstToken: true,
  })
  const reported = tunnelState(settings)
  const routes = useTunnelRoutes(settings.enabled).data?.routes ?? []
  // Connected is not healthy while a route recently failed.
  const state =
    reported === 'connected' && routes.some((r) => r.error)
      ? 'degraded'
      : reported
  const healthy = state === 'connected'

  function errorText(error: { status: number; message: string }) {
    return error.status === 501 ? t('form.masterKey') : error.message
  }

  const alerts = (
    <SettingsFormAlerts
      alerts={[
        state === 'error' && settings.message
          ? { key: 'status', message: settings.message }
          : null,
        formError ? { key: 'form', message: formError } : null,
        updateSettings.isError
          ? { key: 'update', message: errorText(updateSettings.error) }
          : null,
      ]}
    />
  )
  const blocked =
    settings.status === 'degraded' &&
    settings.problem !== 'origin' &&
    Boolean(settings.commands?.length || settings.dsm)

  return (
    <div className="space-y-4">
      <Card>
        <CardContent className="space-y-6">
          <TunnelHealth
            state={state}
            routes={routes}
            busy={updateSettings.isPending}
            onTurnOn={
              !settings.enabled && settings.has_token
                ? () => updateSettings.mutate({ enabled: true })
                : undefined
            }
          />
          {alerts}
          {blocked ? <TunnelBlockedNotice settings={settings} /> : null}
          {settings.problem === 'origin' && routes.length === 0 ? (
            <p className="text-sm text-tone-warning">{settings.message}</p>
          ) : null}
          {settings.has_token ? null : (
            <TunnelSetup
              token={token}
              pending={pending}
              saving={updateSettings.isPending}
              onToken={(value) => setToken(extractTunnelToken(value))}
              onSubmit={handleSubmit}
            />
          )}
          {healthy ? <NextSteps hostname={routes[0]?.hostname} /> : null}
        </CardContent>
      </Card>

      {settings.enabled ? (
        <Card>
          <CardHeader>
            <CardTitle>{t('routes.title')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            {routes.length > 0 ? (
              <TunnelRoutes routes={routes} />
            ) : settings.services ? (
              <TunnelServiceUrls services={settings.services} />
            ) : null}
            <TunnelCheck hostname={routes[0]?.hostname} />
          </CardContent>
        </Card>
      ) : null}

      <Card>
        <CardContent className="-my-2 divide-y divide-border">
          {settings.has_token ? (
            <HelpRow title={t('health.settings')} defaultOpen={state === 'off'}>
              <form onSubmit={handleSubmit} className="space-y-4">
                <Field>
                  <FieldLabel htmlFor="cloudflare-tunnel-token">
                    {t('form.tokenLabel')}
                  </FieldLabel>
                  <Input
                    id="cloudflare-tunnel-token"
                    type="password"
                    autoComplete="off"
                    className="max-w-xl"
                    value={token}
                    onChange={(e) => {
                      setToken(extractTunnelToken(e.target.value))
                    }}
                    disabled={pending}
                    placeholder="••••••••••••"
                  />
                  <FieldDescription>{t('form.tokenStored')}</FieldDescription>
                </Field>
                <div className="max-w-xl">
                  <SettingsEnabledRow
                    label={t('form.enabled')}
                    description={t('form.enabledHint')}
                    checked={enabled}
                    onCheckedChange={setEnabled}
                    disabled={pending}
                    ariaLabel={t('form.enabledAria')}
                  />
                </div>
                <ConfirmAction
                  title={t('disconnect.title')}
                  consequences={[
                    t('disconnect.stops'),
                    t('disconnect.token'),
                    t('disconnect.cloudflare'),
                  ]}
                  confirmLabel={t('disconnect.confirm')}
                  pendingLabel={t('disconnect.pending')}
                  pending={disconnect.isPending}
                  error={
                    disconnect.isError ? errorText(disconnect.error) : null
                  }
                  onOpenChange={() => {
                    disconnect.reset()
                  }}
                  onConfirm={handleDisconnect}
                  trigger={(openDialog) => (
                    <SettingsFormActions
                      pending={pending}
                      savePending={updateSettings.isPending}
                      saveLabel={t('form.save')}
                      savingLabel={t('form.saving')}
                      showSecondary
                      secondaryPending={disconnect.isPending}
                      secondaryLabel={t('disconnect.confirm')}
                      secondaryPendingLabel={t('disconnect.pending')}
                      onSecondaryClick={openDialog}
                    />
                  )}
                />
              </form>
            </HelpRow>
          ) : null}
          {settings.services && routes.length > 0 ? (
            <HelpRow title={t('setup.addresses')}>
              <TunnelServiceUrls services={settings.services} />
            </HelpRow>
          ) : null}
          <TunnelElsewhere />
          {settings.has_token ? (
            <TunnelFirewallHelp
              network={settings.network}
              services={settings.services}
              dsm={settings.dsm}
            />
          ) : null}
          {settings.has_token ? <TunnelLogs /> : null}
        </CardContent>
      </Card>
    </div>
  )
}
