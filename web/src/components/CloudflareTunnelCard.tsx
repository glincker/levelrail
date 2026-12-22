import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { VariantProps } from 'class-variance-authority'
import { useTranslation } from 'react-i18next'
import {
  tunnelState,
  useDisconnectCloudflareTunnel,
  useUpdateCloudflareTunnelSettings,
  type CloudflareTunnelSettings,
  type TunnelState,
} from '../queries/cloudflareTunnel'
import type { badgeVariants } from '@/components/ui/badge'
import { StatusBadge } from '@/components/ui/status-badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { BrandIcon } from './BrandIcon'
import { StepList } from './cloudflareTunnel/StepList'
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

const STATE_VARIANT: Record<
  TunnelState,
  VariantProps<typeof badgeVariants>['variant']
> = {
  connected: 'success',
  connecting: 'muted',
  degraded: 'warning',
  error: 'destructive',
  off: 'muted',
}

const STATE_ICON: Record<TunnelState, UiIcon> = {
  connected: CircleCheckGlassIcon,
  connecting: CircleMinusGlassIcon,
  degraded: CircleAlertGlassIcon,
  error: CircleAlertGlassIcon,
  off: CircleMinusGlassIcon,
}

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
  const state = tunnelState(settings)

  function errorText(error: { status: number; message: string }) {
    return error.status === 501 ? t('form.masterKey') : error.message
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <BrandIcon name="cloudflare" className="size-5" />
          {t('title')}
          <span role="status">
            <StatusBadge
              variant={STATE_VARIANT[state]}
              label={t(`state.${state}`)}
              icon={STATE_ICON[state]}
            />
          </span>
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-5">
        {state === 'degraded' ? (
          <TunnelBlockedNotice settings={settings} />
        ) : null}

        <StepList
          label={t('progress.label')}
          steps={[
            {
              key: 'token',
              label: t('progress.created'),
              done: settings.has_token,
              next: t('progress.createdNext'),
            },
            {
              key: 'connector',
              label: t('progress.connected'),
              done: state === 'connected' || state === 'degraded',
              next: t('progress.connectedNext'),
            },
            {
              key: 'hostname',
              label: t('progress.hostname'),
              done: false,
              next: (
                <a
                  href="/hubs/cloudflare?tab=tunnels"
                  className="underline underline-offset-2"
                >
                  {t('progress.hostnameNext')}
                </a>
              ),
            },
          ]}
        />

        <TunnelSetupSteps defaultOpen={!settings.has_token} />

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
                settings.has_token ? '••••••••••••' : t('form.tokenPlaceholder')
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
                ? { key: 'update', message: errorText(updateSettings.error) }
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

        <TunnelElsewhere />

        <TunnelFirewallHelp
          network={settings.network}
          defaultOpen={state === 'error'}
        />
        {settings.has_token ? <TunnelLogs /> : null}
      </CardContent>
    </Card>
  )
}
