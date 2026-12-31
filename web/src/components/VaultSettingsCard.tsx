import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { VaultSettings } from '../queries/vault'
import { useDisconnectVault, useUpdateVaultSettings } from '../queries/vault'
import { Card, CardContent } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  SettingsEnabledRow,
  SettingsFormActions,
  SettingsFormAlerts,
} from './SettingsCard'
import { WarningsBanner } from './WarningsBanner'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

// Instance-level external HashiCorp Vault connection: GET/PUT/DELETE
// /api/v1/settings/vault. Not built on useTokenToggleForm
// (SettingsCard.tsx): that hook's TokenSettingsRequest shape is
// {enabled, token?} only, too narrow for Vault's address/auth_method/
// namespace/role_id/credential fields, so this owns its own form state
// instead, following the same enabled/credential/formError/pending
// shape that hook establishes for the two simpler cards.
export function VaultSettingsCard({ settings }: { settings: VaultSettings }) {
  const { t } = useTranslation('settings')
  const { t: tSecurity } = useTranslation('security')
  const [confirming, setConfirming] = useState(false)
  const updateSettings = useUpdateVaultSettings()
  const disconnect = useDisconnectVault()

  const [enabled, setEnabled] = useState(settings.enabled)
  const [address, setAddress] = useState(settings.address)
  const [authMethod, setAuthMethod] = useState<'token' | 'approle'>(
    settings.auth_method,
  )
  const [namespace, setNamespace] = useState(settings.namespace ?? '')
  const [roleID, setRoleID] = useState(settings.role_id ?? '')
  const [mountPath, setMountPath] = useState(settings.mount_path)
  const [credential, setCredential] = useState('')
  const [formError, setFormError] = useState<string | null>(null)

  const pending = updateSettings.isPending || disconnect.isPending

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    setFormError(null)
    if (enabled && !address.trim()) {
      setFormError(t('vaultCard.addressRequired'))
      return
    }
    if (authMethod === 'approle' && !roleID.trim()) {
      setFormError(t('vaultCard.roleRequired'))
      return
    }
    if (enabled && !settings.has_credential && !credential.trim()) {
      setFormError(
        authMethod === 'approle'
          ? t('vaultCard.secretIdRequired')
          : t('vaultCard.tokenRequired'),
      )
      return
    }
    updateSettings.mutate(
      {
        enabled,
        address: address.trim(),
        auth_method: authMethod,
        namespace: namespace.trim() || undefined,
        role_id: roleID.trim() || undefined,
        mount_path: mountPath.trim() || undefined,
        credential: credential.trim() || undefined,
      },
      {
        onSuccess: () => {
          setCredential('')
        },
      },
    )
  }

  function handleDisconnect() {
    disconnect.mutate(undefined, {
      onSuccess: () => {
        setConfirming(false)
        setEnabled(false)
        setCredential('')
      },
    })
  }

  return (
    <Card>
      <CardContent>
        <form onSubmit={handleSubmit} className="space-y-4">
          <WarningsBanner
            title={t('secretBackend.warningsTitle')}
            warnings={settings.warnings}
          />
          <SettingsEnabledRow
            description={t('vaultCard.enableDescription')}
            checked={enabled}
            onCheckedChange={setEnabled}
            disabled={pending}
            ariaLabel={t('vaultCard.enabledLabel')}
          />

          <Field>
            <FieldLabel htmlFor="vault-address">
              {t('vaultCard.address')}
            </FieldLabel>
            <Input
              id="vault-address"
              placeholder="https://vault.internal:8200"
              autoComplete="off"
              value={address}
              onChange={(e) => {
                setAddress(e.target.value)
              }}
              disabled={pending}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="vault-auth-method">
              {t('vaultCard.authMethod')}
            </FieldLabel>
            <Select
              value={authMethod}
              onValueChange={(v) => {
                setAuthMethod(v as 'token' | 'approle')
              }}
              disabled={pending}
            >
              <SelectTrigger id="vault-auth-method">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="token">{t('vaultCard.token')}</SelectItem>
                <SelectItem value="approle">AppRole</SelectItem>
              </SelectContent>
            </Select>
          </Field>

          {authMethod === 'approle' ? (
            <Field>
              <FieldLabel htmlFor="vault-role-id">
                {t('vaultCard.roleId')}
              </FieldLabel>
              <Input
                id="vault-role-id"
                autoComplete="off"
                value={roleID}
                onChange={(e) => {
                  setRoleID(e.target.value)
                }}
                disabled={pending}
              />
              <FieldDescription>{t('vaultCard.roleIdHelp')}</FieldDescription>
            </Field>
          ) : null}

          <Field>
            <FieldLabel htmlFor="vault-credential">
              {authMethod === 'approle'
                ? t('vaultCard.secretId')
                : t('vaultCard.vaultToken')}
            </FieldLabel>
            <Input
              id="vault-credential"
              type="password"
              autoComplete="off"
              value={credential}
              onChange={(e) => {
                setCredential(e.target.value)
              }}
              disabled={pending}
              placeholder={
                settings.has_credential ? '••••••••••••' : t('vaultCard.paste')
              }
            />
            <FieldDescription>
              {settings.has_credential
                ? t('vaultCard.configured')
                : t('vaultCard.none')}
            </FieldDescription>
          </Field>

          <Field>
            <FieldLabel htmlFor="vault-namespace">
              {t('vaultCard.namespace')}
            </FieldLabel>
            <Input
              id="vault-namespace"
              autoComplete="off"
              value={namespace}
              onChange={(e) => {
                setNamespace(e.target.value)
              }}
              disabled={pending}
              placeholder={t('vaultCard.namespacePlaceholder')}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="vault-mount-path">
              {t('vaultCard.mountPath')}
            </FieldLabel>
            <Input
              id="vault-mount-path"
              autoComplete="off"
              value={mountPath}
              onChange={(e) => {
                setMountPath(e.target.value)
              }}
              disabled={pending}
              placeholder="secret"
            />
          </Field>

          <SettingsFormAlerts
            alerts={[
              formError ? { key: 'form', message: formError } : null,
              updateSettings.isError
                ? { key: 'update', message: updateSettings.error.message }
                : null,
              disconnect.isError
                ? { key: 'disconnect', message: disconnect.error.message }
                : null,
            ]}
          />

          <SettingsFormActions
            pending={pending}
            savePending={updateSettings.isPending}
            showSecondary={settings.enabled || settings.has_credential}
            secondaryPending={disconnect.isPending}
            secondaryLabel={t('vaultCard.disconnect')}
            secondaryPendingLabel={t('vaultCard.disconnecting')}
            onSecondaryClick={() => {
              setConfirming(true)
            }}
          />
        </form>
        <ConfirmDialog
          open={confirming}
          onOpenChange={setConfirming}
          title={tSecurity('vaultDisconnect.title')}
          description={tSecurity('vaultDisconnect.body')}
          confirmLabel={tSecurity('vaultDisconnect.confirm')}
          tone="destructive"
          pending={disconnect.isPending}
          error={disconnect.isError ? disconnect.error.message : null}
          onConfirm={handleDisconnect}
        />
      </CardContent>
    </Card>
  )
}
