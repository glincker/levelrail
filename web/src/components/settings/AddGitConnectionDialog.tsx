import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { BrandTile } from '../BrandLogoBadge'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { gitRedirectUri } from '../../lib/gitHost'
import { presetsFor } from '../../lib/gitPresets'
import { GitConnectGuide } from './GitConnectGuide'
import { GitCredentialFields } from './GitCredentialFields'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import {
  useCreateGitConnection,
  useTestGitConnection,
} from '../../queries/gitConnections'
import type {
  GitConnectionProvider,
  GitProviderConnection,
} from '../../types/gitConnections'
import { useServerBase } from '../../lib/serverAddress'

const NEW_APP = 'new'

const DEFAULT_INSTANCE: Record<GitConnectionProvider, string> = {
  gitlab: 'https://gitlab.com',
  gitea: '',
  forgejo: '',
  bitbucket: '',
  bitbucket_server: '',
  azure_devops: 'https://dev.azure.com/',
}

// Bitbucket Server has no mark of its own in thesvg, so it shows Bitbucket's.
const BRAND_MARK: Record<GitConnectionProvider, string> = {
  gitlab: 'gitlab',
  gitea: 'gitea',
  forgejo: 'forgejo',
  bitbucket: 'bitbucket',
  bitbucket_server: 'bitbucket',
  azure_devops: 'azure-devops',
}

// Registers an OAuth application (or, for Bitbucket Server, a personal access
// token) as one more connection. It never replaces an existing one.
export function AddGitConnectionDialog({
  provider,
  existing,
  open,
  onOpenChange,
  onUseToken,
}: Readonly<{
  provider: GitConnectionProvider
  existing: GitProviderConnection[]
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Closes this dialog and opens the token form, the way out of OAuth. */
  onUseToken?: () => void
}>) {
  const { base } = useServerBase()
  const { t } = useTranslation('settings')
  const create = useCreateGitConnection()
  const probe = useTestGitConnection()
  const [source, setSource] = useState(NEW_APP)
  const [instanceUrl, setInstanceUrl] = useState(DEFAULT_INSTANCE[provider])
  const [clientId, setClientId] = useState('')
  const [clientSecret, setClientSecret] = useState('')
  const [token, setToken] = useState('')
  const [label, setLabel] = useState('')
  const [presetId, setPresetId] = useState('')
  const presets = presetsFor(provider)
  const preset = presets.find((p) => p.id === presetId)

  const tokenAuth =
    provider === 'bitbucket_server' || provider === 'azure_devops'
  const reusing = !tokenAuth && source !== NEW_APP
  const needsInstance = provider !== 'bitbucket'
  const effectiveInstance = preset ? preset.instanceUrl : instanceUrl
  const canSubmit = tokenAuth
    ? token.trim() !== '' && effectiveInstance.trim() !== ''
    : reusing ||
      (clientId.trim() !== '' &&
        clientSecret.trim() !== '' &&
        (!needsInstance || effectiveInstance.trim() !== ''))

  function reset() {
    setSource(NEW_APP)
    setInstanceUrl(DEFAULT_INSTANCE[provider])
    setClientId('')
    setClientSecret('')
    setToken('')
    setLabel('')
    setPresetId('')
    create.reset()
    probe.reset()
  }

  function submit() {
    create.mutate(
      {
        provider,
        label: label.trim() || undefined,
        ...(tokenAuth
          ? { instance_url: effectiveInstance.trim(), token: token.trim() }
          : reusing
            ? { reuse_connection_id: source }
            : {
                instance_url: needsInstance
                  ? effectiveInstance.trim()
                  : undefined,
                client_id: clientId.trim(),
                client_secret: clientSecret,
              }),
      },
      {
        onSuccess: (created) => {
          toast.add({
            title: t('gitConnections.toast.added'),
            description: t('gitConnections.toast.addedBody'),
            type: 'success',
          })
          reset()
          onOpenChange(false)
          if (created.authorize_path) {
            window.location.assign(created.authorize_path)
          }
        },
      },
    )
  }

  const callback = gitRedirectUri(base, provider)

  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!next) reset()
        onOpenChange(next)
      }}
    >
      <SheetContent className="overflow-y-auto data-[side=right]:sm:max-w-2xl">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <BrandTile
              name={preset ? preset.brand : BRAND_MARK[provider]}
              label={t(`gitConnections.add.title.${provider}`)}
              size="sm"
            />
            {t(`gitConnections.add.title.${provider}`)}
          </SheetTitle>
          <SheetDescription>
            {tokenAuth
              ? t('gitConnections.add.tokenDescription')
              : t('gitConnections.add.description', { callback })}
          </SheetDescription>
        </SheetHeader>
        <div className="space-y-4 px-4">
          {existing.length > 0 && !tokenAuth ? (
            <Field>
              <FieldLabel htmlFor="git-conn-source">
                {t('gitConnections.add.application')}
              </FieldLabel>
              <Select
                value={source}
                onValueChange={(v) => setSource(v ?? NEW_APP)}
              >
                <SelectTrigger id="git-conn-source" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NEW_APP}>
                    {t('gitConnections.add.newApplication')}
                  </SelectItem>
                  {existing.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {t('gitConnections.add.reuse', { label: c.label })}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <FieldDescription>
                {t('gitConnections.add.applicationHelp')}
              </FieldDescription>
            </Field>
          ) : null}
          {tokenAuth ? (
            <Field>
              <FieldLabel htmlFor="git-conn-token">
                {t('gitConnections.add.token')}
              </FieldLabel>
              <SecretInput
                id="git-conn-token"
                autoComplete="off"
                spellCheck={false}
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
              <FieldDescription>
                {provider === 'azure_devops'
                  ? t('gitConnections.add.tokenHelpAzure')
                  : t('gitConnections.add.tokenHelp')}
              </FieldDescription>
            </Field>
          ) : null}
          {reusing ? null : (
            <>
              {presets.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {presets.map((p) => (
                    <Button
                      key={p.id}
                      type="button"
                      size="sm"
                      variant={presetId === p.id ? 'default' : 'outline'}
                      aria-pressed={presetId === p.id}
                      onClick={() => setPresetId(presetId === p.id ? '' : p.id)}
                    >
                      {t(`gitConnections.presets.${p.id}`, {
                        defaultValue: p.name,
                      })}
                    </Button>
                  ))}
                </div>
              ) : null}
              {needsInstance && !preset ? (
                <Field>
                  <FieldLabel htmlFor="git-conn-instance">
                    {t('gitConnections.add.instanceUrl')}
                  </FieldLabel>
                  <Input
                    id="git-conn-instance"
                    className="font-mono"
                    autoComplete="off"
                    spellCheck={false}
                    value={instanceUrl}
                    onChange={(e) => setInstanceUrl(e.target.value)}
                  />
                  <FieldDescription>
                    {provider === 'azure_devops'
                      ? t('gitConnections.add.instanceHelpAzure')
                      : tokenAuth
                        ? t('gitConnections.add.instanceHelpServer')
                        : t('gitConnections.add.instanceHelp')}
                  </FieldDescription>
                </Field>
              ) : null}
              {tokenAuth ? null : (
                <GitConnectGuide
                  provider={provider}
                  baseUrl={effectiveInstance}
                  onUseToken={onUseToken}
                />
              )}
              {tokenAuth ? null : (
                <GitCredentialFields
                  provider={provider}
                  clientId={clientId}
                  clientSecret={clientSecret}
                  onClientId={setClientId}
                  onClientSecret={setClientSecret}
                />
              )}
            </>
          )}
          <Field>
            <FieldLabel htmlFor="git-conn-label">
              {t('gitConnections.add.label')}
            </FieldLabel>
            <Input
              id="git-conn-label"
              maxLength={80}
              value={label}
              onChange={(e) => setLabel(e.target.value)}
            />
            <FieldDescription>
              {t('gitConnections.add.labelHelp')}
            </FieldDescription>
          </Field>
          {needsInstance && !reusing ? (
            <div className="space-y-2">
              <Button
                type="button"
                variant="outline"
                disabled={effectiveInstance.trim() === '' || probe.isPending}
                onClick={() =>
                  probe.mutate({
                    provider,
                    instance_url: effectiveInstance.trim(),
                    token: tokenAuth ? token.trim() || undefined : undefined,
                  })
                }
              >
                <PlugGlassIcon className="size-5" aria-hidden="true" />
                {probe.isPending
                  ? t('gitConnections.add.testing')
                  : t('gitConnections.add.test')}
              </Button>
              {probe.data?.ok ? (
                <p role="status" className="text-sm text-muted-foreground">
                  {probe.data.account
                    ? t('gitConnections.add.testOkAccount', {
                        account: probe.data.account,
                      })
                    : t('gitConnections.add.testOk')}
                </p>
              ) : null}
              {probe.data && !probe.data.ok && probe.data.kind !== 'ok' ? (
                <div role="alert" className="space-y-1 text-sm">
                  <p className="text-destructive">
                    {t(
                      `gitConnections.add.testKind.${probe.data.kind}.message`,
                    )}
                  </p>
                  <p className="text-muted-foreground">
                    {t('gitConnections.add.fixLabel')}:{' '}
                    {t(`gitConnections.add.testKind.${probe.data.kind}.fix`)}
                  </p>
                </div>
              ) : null}
              {probe.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {probe.error.message}
                </p>
              ) : null}
            </div>
          ) : null}
          {create.error ? (
            <p role="alert" className="text-sm text-destructive">
              {create.error.message}
            </p>
          ) : null}
        </div>
        <SheetFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            {t('gitConnections.add.cancel')}
          </Button>
          <Button
            type="button"
            disabled={!canSubmit || create.isPending}
            onClick={submit}
          >
            <PlusGlassIcon className="size-5" aria-hidden="true" />
            {create.isPending
              ? t(
                  tokenAuth
                    ? 'gitConnections.add.verifying'
                    : 'gitConnections.add.saving',
                )
              : t(
                  tokenAuth
                    ? 'gitConnections.add.connect'
                    : 'gitConnections.add.submit',
                )}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
