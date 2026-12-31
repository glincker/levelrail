import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CopyGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { VariantProps } from 'class-variance-authority'
import type { RegistrySettings } from '../queries/registry'
import {
  useDisableRegistry,
  useUpdateRegistrySettings,
} from '../queries/registry'
import type { badgeVariants } from '@/components/ui/badge'
import { StatusBadge } from '@/components/ui/status-badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Card, CardContent } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  SettingsEnabledRow,
  SettingsFormActions,
  SettingsFormAlerts,
} from './SettingsCard'

const STATUS_VARIANT: Record<
  RegistrySettings['status'],
  VariantProps<typeof badgeVariants>['variant']
> = {
  running: 'success',
  error: 'destructive',
  stopped: 'muted',
}

const STATUS_ICON: Record<RegistrySettings['status'], UiIcon> = {
  running: CircleCheckGlassIcon,
  error: CircleAlertGlassIcon,
  stopped: CircleMinusGlassIcon,
}

export function RegistryStatusBadge({
  status,
}: {
  status: RegistrySettings['status']
}) {
  const { t } = useTranslation('settings')
  return (
    <StatusBadge
      variant={STATUS_VARIANT[status]}
      label={t(`registryPage.${status}`)}
      icon={STATUS_ICON[status]}
    />
  )
}

function RegistryCommands({
  host,
  username,
}: {
  host: string
  username: string
}) {
  const { t } = useTranslation('registryCredentials')
  const commands = [
    `docker login ${host} -u ${username}`,
    `docker push ${host}/my-app:latest`,
    `docker pull ${host}/my-app:latest`,
  ]
  return (
    <div className="space-y-1.5">
      <p className="text-xs text-muted-foreground">{t('commands.hint')}</p>
      <ul className="space-y-1">
        {commands.map((command) => (
          <li
            key={command}
            className="flex items-center gap-2 rounded-lg bg-muted/50 py-1 pr-1 pl-2"
          >
            <code className="min-w-0 flex-1 text-xs break-all">{command}</code>
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t('commands.copy', { command })}
              onClick={() => {
                void copyText(command)
              }}
            >
              <CopyGlassIcon className="size-4.5" aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}

// Instance-level built-in container registry: GET/PUT/DELETE
// /api/v1/settings/registry. One registry per control plane (not
// per-app), matching store.RegistrySettings' own single-row shape. The
// password is platform-generated and paste-once: it only ever appears in
// the response to the PUT call that generates it (the first enable),
// mirroring CreateTokenDialog's own "copy this now, it will not be shown
// again" treatment for a comparable platform-generated secret.
export function RegistrySettingsCard({
  settings,
}: {
  settings: RegistrySettings
}) {
  const [enabled, setEnabled] = useState(settings.enabled)
  const [host, setHost] = useState(settings.host ?? '')
  const [formError, setFormError] = useState<string | null>(null)
  const [revealedPassword, setRevealedPassword] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [confirmingDisable, setConfirmingDisable] = useState(false)
  const { t } = useTranslation('settings')
  const updateSettings = useUpdateRegistrySettings()
  const disable = useDisableRegistry()

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    setFormError(null)
    setRevealedPassword(null)
    if (enabled && !host.trim()) {
      setFormError(t('registryPage.hostRequired'))
      return
    }
    updateSettings.mutate(
      { enabled, host: host.trim() || undefined },
      {
        onSuccess: (updated) => {
          toast.add({ title: t('registryPage.saved'), type: 'success' })
          if (updated.password) {
            setRevealedPassword(updated.password)
          }
        },
      },
    )
  }

  function handleDisable() {
    disable.mutate(undefined, {
      onSuccess: () => {
        setConfirmingDisable(false)
        setEnabled(false)
        setHost('')
        setRevealedPassword(null)
        toast.add({ title: t('registryPage.disabledToast'), type: 'success' })
      },
    })
  }

  function copyPassword() {
    if (!revealedPassword) {
      return
    }
    void copyText(revealedPassword, () => {
      setCopied(true)
    })
  }

  const pending = updateSettings.isPending || disable.isPending

  return (
    <Card>
      <CardContent>
        <form
          onSubmit={(e) => {
            handleSubmit(e)
          }}
          className="space-y-4"
        >
          <SettingsEnabledRow
            description={t('registryPage.intro')}
            checked={enabled}
            onCheckedChange={setEnabled}
            disabled={pending}
            ariaLabel={t('registryPage.enabledLabel')}
          />

          <Field>
            <FieldLabel htmlFor="registry-host">
              {t('registryPage.host')}
            </FieldLabel>
            <Input
              id="registry-host"
              value={host}
              onChange={(e) => {
                setHost(e.target.value)
              }}
              disabled={pending}
              placeholder="registry.internal.example.com"
            />
            <FieldDescription>{t('registryPage.hostHint')}</FieldDescription>
          </Field>

          {settings.has_credentials ? (
            <p className="text-sm text-muted-foreground">
              <Trans
                t={t}
                i18nKey="registryPage.credentials"
                values={{ username: settings.username }}
                components={{ code: <code className="text-xs" /> }}
              />
            </p>
          ) : null}

          {settings.enabled && settings.host ? (
            <RegistryCommands
              host={settings.host}
              username={settings.username ?? 'levelrail'}
            />
          ) : null}

          {revealedPassword ? (
            <div className="space-y-4">
              <Banner variant="warning" title={t('registryPage.copyNow')}>
                {t('registryPage.notShownAgain')}
              </Banner>
              <div className="flex items-center gap-2 rounded-lg bg-muted/50 p-2">
                <code className="min-w-0 flex-1 overflow-x-auto text-xs break-all">
                  {revealedPassword}
                </code>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={copyPassword}
                >
                  {copied ? (
                    <CheckGlassIcon size="1.4em" />
                  ) : (
                    <CopyGlassIcon size="1.4em" />
                  )}
                  {copied ? t('registryPage.copied') : t('registryPage.copy')}
                </Button>
              </div>
              <p className="text-xs text-muted-foreground">
                docker login {host || 'HOST'} -u{' '}
                {settings.username ?? 'levelrail'}
              </p>
            </div>
          ) : null}

          <SettingsFormAlerts
            alerts={[
              settings.status === 'error' && settings.message
                ? { key: 'status', message: settings.message }
                : null,
              formError ? { key: 'form', message: formError } : null,
              updateSettings.isError
                ? { key: 'update', message: updateSettings.error.message }
                : null,
              disable.isError
                ? { key: 'disable', message: disable.error.message }
                : null,
            ]}
          />

          <SettingsFormActions
            pending={pending}
            savePending={updateSettings.isPending}
            showSecondary={settings.enabled || settings.has_credentials}
            secondaryPending={disable.isPending}
            secondaryLabel={t('registryPage.disable')}
            secondaryPendingLabel={t('registryPage.disabling')}
            onSecondaryClick={() => {
              disable.reset()
              setConfirmingDisable(true)
            }}
          />
        </form>
        <ConfirmDialog
          open={confirmingDisable}
          onOpenChange={setConfirmingDisable}
          tone="destructive"
          title={t('registryPage.disableConfirm.title')}
          description={t('registryPage.disableConfirm.body')}
          confirmLabel={t('registryPage.disableConfirm.action')}
          pending={disable.isPending}
          error={disable.error?.message}
          onConfirm={handleDisable}
        />
      </CardContent>
    </Card>
  )
}
