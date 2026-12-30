import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  CheckGlassIcon,
  CircleCheckGlassIcon,
  PackageGlassIcon,
  PlugGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { Input } from '@/components/ui/input'
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { BrandTile } from '../BrandLogoBadge'
import { UrlDialog } from '../kit/UrlDialog'
import { NamedTargetField } from '../kit/NamedTargetField'
import { appKeys, fetchApps } from '../../queries/apps'
import { useProjectListOptional } from '../../queries/projects'
import { useDialogParam, useUrlDialog } from '../kit/useUrlDialog'
import {
  useCreatePackageRegistry,
  useDeletePackageRegistry,
  usePackageRegistries,
  useTestPackageRegistry,
} from '../../queries/registryVendors'
import type {
  ConnectionTestResult,
  PackageEcosystem,
  PackageRegistry,
  PackageRegistryScope,
} from '../../types/registryVendor'
import { TruncatedText } from '@/components/ui/TruncatedText'

export const PACKAGE_DIALOG_VALUE = 'package-registry'
const DIALOG_PARAMS = ['ecosystem'] as const

const ECOSYSTEMS: readonly PackageEcosystem[] = [
  'npm',
  'pypi',
  'maven',
  'nuget',
  'cargo',
  'go',
  'rubygems',
]

const ECOSYSTEM_BRAND: Record<PackageEcosystem, string> = {
  npm: 'npm',
  pypi: 'pypi',
  maven: 'maven',
  nuget: 'nuget',
  cargo: 'cargo',
  go: 'go',
  rubygems: 'rubygems',
}

const ECOSYSTEM_LABEL_KEYS = {
  npm: 'packageRegistries.ecosystems.npm',
  pypi: 'packageRegistries.ecosystems.pypi',
  maven: 'packageRegistries.ecosystems.maven',
  nuget: 'packageRegistries.ecosystems.nuget',
  cargo: 'packageRegistries.ecosystems.cargo',
  go: 'packageRegistries.ecosystems.go',
  rubygems: 'packageRegistries.ecosystems.rubygems',
} as const

const SCOPE_LABEL_KEYS = {
  instance: 'packageRegistries.scopes.instance',
  project: 'packageRegistries.scopes.project',
  app: 'packageRegistries.scopes.app',
} as const

function isEcosystem(v: string | undefined): v is PackageEcosystem {
  return ECOSYSTEMS.some((e) => e === v)
}

// Only mounted for a project or app scope, so instance scope asks nothing.
function ScopeRefField({
  scope,
  value,
  onChange,
}: {
  scope: 'project' | 'app'
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const projects = useProjectListOptional().data
  // Unscoped, so the header filters do not narrow the choices.
  const apps = useQuery({
    queryKey: appKeys.list(),
    queryFn: ({ signal }) => fetchApps(undefined, undefined, signal),
    retry: false,
    enabled: scope === 'app',
  }).data
  const options =
    scope === 'project'
      ? Array.isArray(projects)
        ? projects.map((p) => ({ value: p.id, label: p.name }))
        : null
      : Array.isArray(apps)
        ? apps.map((a) => ({ value: a.name, label: a.name }))
        : null
  return (
    <NamedTargetField
      aria-label={t('packageRegistries.scopeRef')}
      options={options}
      value={value}
      onChange={onChange}
      placeholder={t(
        scope === 'project'
          ? 'packageRegistries.pickProject'
          : 'packageRegistries.pickApp',
      )}
      inputPlaceholder={t('packageRegistries.scopeRefPlaceholder')}
    />
  )
}

function AddForm({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const [rawEcosystem, setEcosystem] = useDialogParam('ecosystem')
  const ecosystem: PackageEcosystem = isEcosystem(rawEcosystem)
    ? rawEcosystem
    : 'npm'
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [username, setUsername] = useState('')
  const [secret, setSecret] = useState('')
  const [patterns, setPatterns] = useState('')
  const [scope, setScope] = useState<PackageRegistryScope>('instance')
  const [scopeRef, setScopeRef] = useState('')
  const create = useCreatePackageRegistry()
  const ready =
    name.trim() !== '' &&
    url.trim() !== '' &&
    secret !== '' &&
    (scope === 'instance' || scopeRef.trim() !== '')

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!ready) return
    create.mutate(
      {
        name: name.trim(),
        ecosystem,
        url: url.trim(),
        username: username.trim() || undefined,
        secret,
        module_patterns: ecosystem === 'go' ? patterns.trim() : undefined,
        scope_kind: scope,
        scope_ref: scope === 'instance' ? undefined : scopeRef.trim(),
      },
      {
        onSuccess: (created) => {
          toast.add({
            title: t('packageRegistries.saved', { name: created.name }),
            type: 'success',
          })
          onDone()
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <div role="radiogroup" className="flex flex-wrap gap-2">
        {ECOSYSTEMS.map((e) => (
          <button
            key={e}
            type="button"
            role="radio"
            aria-checked={e === ecosystem}
            onClick={() => setEcosystem(e)}
            className={cn(
              'flex items-center gap-2 rounded-lg border px-2.5 py-1.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring',
              e === ecosystem
                ? 'border-state-accent bg-state-selected font-medium'
                : 'border-border hover:bg-muted/50',
            )}
          >
            <BrandTile
              name={ECOSYSTEM_BRAND[e]}
              label={t(ECOSYSTEM_LABEL_KEYS[e])}
              size="xs"
            />
            {t(ECOSYSTEM_LABEL_KEYS[e])}
            {e === ecosystem ? (
              <CheckGlassIcon
                className="size-3.5 text-state-accent"
                aria-hidden="true"
              />
            ) : null}
          </button>
        ))}
      </div>
      <FieldGroup className="gap-4">
        <Field>
          <FieldLabel htmlFor="pkg-name">
            {t('packageRegistries.name')}
          </FieldLabel>
          <Input
            id="pkg-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="pkg-url">
            {t('packageRegistries.url')}
          </FieldLabel>
          <Input
            id="pkg-url"
            className="font-mono"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://registry.example.com/repo"
          />
          <FieldDescription>{t('packageRegistries.urlHelp')}</FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="pkg-username">
            {t('packageRegistries.username')}
          </FieldLabel>
          <Input
            id="pkg-username"
            autoComplete="off"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
          <FieldDescription>
            {t('packageRegistries.usernameHelp')}
          </FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="pkg-secret">
            {t('packageRegistries.secret')}
          </FieldLabel>
          <Input
            id="pkg-secret"
            type="password"
            autoComplete="off"
            className="font-mono"
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
          />
          <FieldDescription>
            {t('packageRegistries.secretHelp')}
          </FieldDescription>
        </Field>
        {ecosystem === 'go' ? (
          <Field>
            <FieldLabel htmlFor="pkg-patterns">
              {t('packageRegistries.patterns')}
            </FieldLabel>
            <Input
              id="pkg-patterns"
              className="font-mono"
              value={patterns}
              onChange={(e) => setPatterns(e.target.value)}
              placeholder="example.com/*"
            />
          </Field>
        ) : null}
        <Field>
          <FieldLabel>{t('packageRegistries.scope')}</FieldLabel>
          <div role="radiogroup" className="flex flex-wrap gap-2">
            {(['instance', 'project', 'app'] as const).map((s) => (
              <button
                key={s}
                type="button"
                role="radio"
                aria-checked={s === scope}
                onClick={() => {
                  if (s !== scope) setScopeRef('')
                  setScope(s)
                }}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  s === scope
                    ? 'border-state-accent bg-state-selected font-medium'
                    : 'border-border hover:bg-muted/50',
                )}
              >
                {t(SCOPE_LABEL_KEYS[s])}
                {s === scope ? (
                  <CheckGlassIcon
                    className="size-3.5 text-state-accent"
                    aria-hidden="true"
                  />
                ) : null}
              </button>
            ))}
          </div>
          {scope !== 'instance' ? (
            <ScopeRefField
              scope={scope}
              value={scopeRef}
              onChange={setScopeRef}
            />
          ) : null}
        </Field>
      </FieldGroup>
      <p className="rounded-(--glinr-radius-element) bg-muted/40 p-3 text-xs text-muted-foreground">
        {t('packageRegistries.buildNote')}
      </p>
      {create.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{create.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <Button type="submit" disabled={!ready || create.isPending}>
        {create.isPending
          ? t('packageRegistries.saving')
          : t('packageRegistries.save')}
      </Button>
    </form>
  )
}

function Row({ registry }: { registry: PackageRegistry }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const test = useTestPackageRegistry()
  const remove = useDeletePackageRegistry()
  const { t: tr } = useTranslation('registryCredentials')
  const [result, setResult] = useState<ConnectionTestResult | null>(null)
  const eco = isEcosystem(registry.ecosystem) ? registry.ecosystem : 'npm'
  return (
    <li className="space-y-1 py-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <BrandTile
          name={ECOSYSTEM_BRAND[eco]}
          label={t(ECOSYSTEM_LABEL_KEYS[eco])}
          labelled
        />
        <div className="min-w-0 flex-1 basis-56">
          <p className="text-sm font-medium">{registry.name}</p>
          <TruncatedText
            as="p"
            text={registry.url}
            className="truncate font-mono text-xs text-muted-foreground"
          />
          <p className="text-xs text-muted-foreground">
            {t(SCOPE_LABEL_KEYS[registry.scope_kind])}
            {registry.scope_ref ? `: ${registry.scope_ref}` : ''}
            {' · '}
            {t('packageRegistries.mountAs', { id: registry.build_secret_id })}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={test.isPending}
          onClick={() => {
            setResult(null)
            test.mutate(registry.id, { onSuccess: setResult })
          }}
        >
          <PlugGlassIcon size="1.4em" aria-hidden="true" />
          {t('packageRegistries.test')}
        </Button>
        <ConfirmAction
          title={tr('packages.removeTitle', { name: registry.name })}
          consequences={[tr('packages.removeConsequence')]}
          confirmLabel={tr('packages.removeConfirm')}
          pending={remove.isPending}
          error={remove.isError ? remove.error.message : null}
          onOpenChange={() => {
            remove.reset()
          }}
          onConfirm={(close) => {
            remove.mutate(registry.id, { onSuccess: close })
          }}
          trigger={(open) => (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-destructive"
              aria-label={t('packageRegistries.remove', {
                name: registry.name,
              })}
              onClick={open}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
          )}
        />
      </div>
      {test.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {test.error.message}
        </p>
      ) : null}
      {result ? (
        <Alert variant={result.ok ? 'default' : 'destructive'}>
          {result.ok ? (
            <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
          ) : (
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
          )}
          <AlertDescription>{result.message}</AlertDescription>
        </Alert>
      ) : null}
    </li>
  )
}

// Private package registries for builds: credentials mounted into
// Dockerfile builds as BuildKit secrets, never as build args or layers.
export function PackageRegistriesCard() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const list = usePackageRegistries()
  const triggerRef = useRef<HTMLButtonElement>(null)
  const dialog = useUrlDialog(PACKAGE_DIALOG_VALUE, 'connect', DIALOG_PARAMS)
  const count = list.data?.length ?? 0
  return (
    <SettingsSection
      id="package-registries"
      icon={<PackageGlassIcon className="size-5" />}
      title={t('packageRegistries.heading')}
      description={t('packageRegistries.subheading')}
      summary={t('registriesPage.sections.packages.summary', {
        ns: 'settingsSections',
        count,
      })}
      keywords="npm pypi maven nuget cargo go rubygems private packages build secrets"
      actions={
        <Button
          ref={triggerRef}
          type="button"
          size="sm"
          onClick={() => dialog.open()}
        >
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('packageRegistries.add')}
        </Button>
      }
    >
      <div className="p-4">
        {list.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{list.error.message}</AlertDescription>
          </Alert>
        ) : !list.data || list.data.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">
            {t('packageRegistries.empty')}
          </p>
        ) : (
          <ul className="divide-y divide-border">
            {list.data.map((r) => (
              <Row key={r.id} registry={r} />
            ))}
          </ul>
        )}
      </div>
      <UrlDialog
        value={PACKAGE_DIALOG_VALUE}
        ownedParams={DIALOG_PARAMS}
        returnFocusRef={triggerRef}
        title={t('packageRegistries.dialogTitle')}
        description={t('packageRegistries.dialogDescription')}
      >
        <AddForm onDone={dialog.close} />
      </UrlDialog>
    </SettingsSection>
  )
}
