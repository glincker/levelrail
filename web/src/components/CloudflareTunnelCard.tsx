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
import { Summary } from '@/components/ui/summary'
import { BrandIcon } from './BrandIcon'
import { extractTunnelToken } from './cloudflareTunnel/connectorCommands'
import { TunnelLogs } from './cloudflareTunnel/TunnelLogs'
import {
  TunnelBlockedNotice,
  TunnelElsewhere,
  TunnelFirewallHelp,
  TunnelSetupSteps,
} from './cloudflareTunnel/TunnelHelp'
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

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <BrandIcon name="cloudflare" className="size-5" />
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-5">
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
        {settings.status === 'degraded' &&
        settings.problem !== 'origin' &&
        (settings.commands?.length || settings.dsm) ? (
          <TunnelBlockedNotice settings={settings} />
        ) : null}
        {settings.problem === 'origin' && routes.length === 0 ? (
          <p className="text-sm text-tone-warning">{settings.message}</p>
        ) : null}
        <TunnelRoutes routes={routes} />
        {settings.enabled ? (
          <TunnelCheck hostname={routes[0]?.hostname} />
        ) : null}
        {healthy ? <NextSteps hostname={routes[0]?.hostname} /> : null}

        <TunnelSetupSteps
          defaultOpen={!settings.has_token}
          services={settings.services}
        />

        <details open={!healthy} className="rounded-lg border border-border">
          <Summary className="rounded-lg px-3 py-2 text-sm font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
            {t('health.settings')}
          </Summary>
          <div className="px-3 pb-3">
            <form onSubmit={handleSubmit} className="space-y-4">
              <Field>
                <FieldLabel htmlFor="cloudflare-tunnel-token">
                  {t('form.tokenLabel')}
                </FieldLabel>
                <Input
                  id="cloudflare-tunnel-token"
                  type="password"
                  autoComplete="off"
                  value={token}
                  onChange={(e) => {
                    setToken(extractTunnelToken(e.target.value))
                  }}
                  disabled={pending}
                  placeholder={
                    settings.has_token
                      ? '••••••••••••'
                      : t('form.tokenPlaceholder')
                  }
                />
                <FieldDescription>
                  {settings.has_token
                    ? t('form.tokenStored')
                    : t('form.tokenMissing')}
                </FieldDescription>
              </Field>

              <SettingsEnabledRow
                label={t('form.enabled')}
                description={t('form.enabledHint')}
                checked={enabled}
                onCheckedChange={setEnabled}
                disabled={pending}
                ariaLabel={t('form.enabledAria')}
              />

              <SettingsFormAlerts
                alerts={[
                  state === 'error' && settings.message
                    ? { key: 'status', message: settings.message }
                    : null,
                  formError ? { key: 'form', message: formError } : null,
                  updateSettings.isError
                    ? {
                        key: 'update',
                        message: errorText(updateSettings.error),
                      }
                    : null,
                ]}
              />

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
                error={disconnect.isError ? errorText(disconnect.error) : null}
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
                    showSecondary={settings.enabled || settings.has_token}
                    secondaryPending={disconnect.isPending}
                    secondaryLabel={t('disconnect.confirm')}
                    secondaryPendingLabel={t('disconnect.pending')}
                    onSecondaryClick={openDialog}
                  />
                )}
              />
            </form>
          </div>
        </details>

        <TunnelElsewhere />

        <TunnelFirewallHelp
          network={settings.network}
          services={settings.services}
          dsm={settings.dsm}
          defaultOpen={state === 'error'}
        />
        {settings.has_token ? <TunnelLogs /> : null}
      </CardContent>
    </Card>
  )
}
