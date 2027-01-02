import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { ProbeCredentialButton } from './registry/ProbeCredentialButton'
import { GitTokenLogin } from './registry/GitTokenLogin'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT, type UntypedT } from '../i18n/untypedNamespaceT'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { z } from 'zod'
import {
  EyeGlassIcon,
  EyeOffGlassIcon,
  PackageGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { BrandTile } from './BrandLogoBadge'
import {
  dockerLoginProblem,
  parseDockerLogin,
  type DockerLogin,
} from '../lib/dockerLogin'
import { PasteToFill, type PasteFilled } from './forms/PasteToFill'
import { useRegistryCredentialFields } from '../queries/useBackupTargetFields'
import { ApiError } from '../lib/apiError'
import { useBrand } from '../hooks/useBrand'
import { getUserTimezone } from '../lib/userPreferences'
import { browserTimeZone, endOfDayInstant } from '../lib/zonedTime'
import {
  useCreateRegistryCredential,
  useTestRegistryCredential,
} from '../queries/registryCredentials'

type RegistryHostPreset =
  'ghcr' | 'dockerhub' | 'gitlab' | 'ecr' | 'gar' | 'acr' | 'custom'

interface RegistryPresetSpec {
  brand?: string
  host?: string
  placeholder: string
  // Suggested credential name and the fixed username some registries use.
  name: string
  username?: string
  hint?: boolean
}

const PRESET_ORDER: RegistryHostPreset[] = [
  'ghcr',
  'dockerhub',
  'gitlab',
  'ecr',
  'gar',
  'acr',
  'custom',
]

// Fixed-host presets fill registry_host directly; account-specific ones
// (ecr/gar/acr) clear it and show the free-text input with a hint, since
// there is no single correct hostname to fill in.
const REGISTRY_HOST_PRESETS: Record<RegistryHostPreset, RegistryPresetSpec> = {
  ghcr: {
    brand: 'github',
    host: 'ghcr.io',
    placeholder: 'ghcr.io',
    name: 'ghcr',
  },
  dockerhub: {
    brand: 'docker',
    host: 'docker.io',
    placeholder: 'docker.io',
    name: 'docker-hub',
  },
  gitlab: {
    brand: 'gitlab',
    host: 'registry.gitlab.com',
    placeholder: 'registry.gitlab.com',
    name: 'gitlab',
  },
  ecr: {
    brand: 'ecr',
    placeholder: '123456789012.dkr.ecr.us-east-1.amazonaws.com',
    name: 'ecr',
    username: 'AWS',
    hint: true,
  },
  gar: {
    brand: 'google-artifact-registry',
    placeholder: 'gcr.io or us-docker.pkg.dev/my-project/my-repo',
    name: 'gar',
    username: '_json_key',
    hint: true,
  },
  acr: {
    brand: 'azure-container-registry',
    placeholder: 'myregistry.azurecr.io',
    name: 'acr',
    hint: true,
  },
  custom: { placeholder: 'registry.example.com', name: '' },
}

const DEFAULT_PRESET: RegistryHostPreset = 'ghcr'

// Mirrors validateCreateRegistryCredentialRequest (internal/api/
// registry_credentials.go): name/registry_host/username/password are
// all always required. Client-side fast feedback only, same reasoning
// createBackupTargetSchema's own comment gives elsewhere.
const createRegistryCredentialSchema = (tx: UntypedT) =>
  z.object({
    name: z.string().trim().min(1, tx('dialog.nameRequired')),
    registry_host: z.string().trim().min(1, tx('dialog.hostRequired')),
    username: z.string().trim().min(1, tx('dialog.usernameRequired')),
    password: z.string().min(1, tx('dialog.passwordRequired')),
    // A plain <input type="date"> value ("" or "YYYY-MM-DD"), converted to
    // a full RFC3339 timestamp on submit. Optional: this platform cannot
    // read an expiry out of an opaque credential string, so it's only ever
    // what the operator already knows and chooses to record.
    expires_at: z.string(),
  })

type CreateRegistryCredentialFormValues = z.infer<
  ReturnType<typeof createRegistryCredentialSchema>
>

const defaultValues: CreateRegistryCredentialFormValues = {
  name: REGISTRY_HOST_PRESETS[DEFAULT_PRESET].name,
  registry_host: REGISTRY_HOST_PRESETS[DEFAULT_PRESET].host ?? '',
  username: '',
  password: '',
  expires_at: '',
}

function presetForHost(host: string): RegistryHostPreset {
  const fixed = PRESET_ORDER.find(
    (id) => REGISTRY_HOST_PRESETS[id].host === host,
  )
  if (fixed) return fixed
  if (/\.dkr\.ecr\..+\.amazonaws\.com$/.test(host)) return 'ecr'
  if (/(^|\.)gcr\.io$|\.pkg\.dev$/.test(host)) return 'gar'
  return host.endsWith('.azurecr.io') ? 'acr' : 'custom'
}

function valuesForHost(host: string): CreateRegistryCredentialFormValues {
  const spec = REGISTRY_HOST_PRESETS[presetForHost(host)]
  return {
    ...defaultValues,
    name: spec.name || host.replace(/[^a-z0-9-]+/gi, '-'),
    registry_host: host,
    username: spec.username ?? '',
  }
}

// Adds a username/password pair for pulling a private image, referenced
// by name from app.yaml's build.registryCredential field. POST
// /api/v1/registry-credentials requires write:sensitive, the same
// ability tier CreateBackupTargetDialog's own doc comment explains for
// the identical reason (a live credential in the request body).
// With initialHost the caller owns the open state and no trigger is drawn.
export function CreateRegistryCredentialDialog({
  initialHost,
  note,
  onDismiss,
  onCreated,
}: {
  initialHost?: string
  /** What saving also changes for the caller. */
  note?: string
  onDismiss?: () => void
  onCreated?: (created: { name: string; registry_host: string }) => void
} = {}) {
  const fields = useRegistryCredentialFields()
  const brand = useBrand()
  const displayName = brand.ShortName || brand.Name
  const [open, setOpen] = useState(Boolean(initialHost))
  const [revealPassword, setRevealPassword] = useState(false)
  const [hostPreset, setHostPreset] = useState<RegistryHostPreset>(() =>
    initialHost ? presetForHost(initialHost) : DEFAULT_PRESET,
  )
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const tx = useUntypedNamespaceT('registryCredentials')
  const { t } = useTranslation('settings')
  const createCredential = useCreateRegistryCredential()
  const testCredential = useTestRegistryCredential()
  const {
    register,
    handleSubmit,
    formState,
    reset,
    setValue,
    getValues,
    control,
  } = useForm<CreateRegistryCredentialFormValues>({
    resolver: zodResolver(createRegistryCredentialSchema(tx)),
    defaultValues: initialHost ? valuesForHost(initialHost) : defaultValues,
  })
  const [probeHost, probeUser, probePassword] = useWatch({
    control,
    name: ['registry_host', 'username', 'password'],
  })

  const selectedPreset = REGISTRY_HOST_PRESETS[hostPreset]
  const hostIsFixed = Boolean(selectedPreset.host)
  const presetCards: PresetCard[] = PRESET_ORDER.map((id) => {
    const label = tx(`presets.items.${id}.label`)
    return {
      id,
      label,
      caption: tx(`presets.items.${id}.caption`),
      icon: REGISTRY_HOST_PRESETS[id].brand ? (
        <BrandTile
          name={REGISTRY_HOST_PRESETS[id].brand}
          label={label}
          size="xs"
        />
      ) : undefined,
    }
  })

  function handleHostPresetChange(preset: RegistryHostPreset) {
    const next = REGISTRY_HOST_PRESETS[preset]
    const prev = REGISTRY_HOST_PRESETS[hostPreset]
    setHostPreset(preset)
    setValue('registry_host', next.host ?? '', {
      shouldValidate: true,
      shouldDirty: true,
    })
    // Only replace the suggested name and username while the operator has not typed their own.
    const { name, username } = getValues()
    if (name === prev.name || name === '') setValue('name', next.name)
    if (username === (prev.username ?? '')) {
      setValue('username', next.username ?? '')
    }
    // A host the operator must type is shown up front, so close Advanced for the fixed ones.
    if (!next.host) setAdvancedOpen(false)
  }

  function fillFromLogin(login: DockerLogin): PasteFilled {
    const before = getValues()
    const beforePreset = hostPreset
    const preset = presetForHost(login.host)
    const moved = login.host !== before.registry_host
    const opts = { shouldDirty: true, shouldValidate: formState.isSubmitted }
    handleHostPresetChange(preset)
    setValue('registry_host', login.host, opts)
    if (login.username) setValue('username', login.username, opts)
    // A password typed for another registry must not follow the new host.
    if (login.password || moved) setValue('password', login.password, opts)
    if (getValues('name') === '') {
      setValue('name', login.host.replace(/[^a-z0-9-]+/gi, '-'))
    }
    const filled = [
      fields.label('registry_host', 'Registry host'),
      login.username && fields.label('username', 'Username'),
      login.password && fields.label('password', 'Password (or access token)'),
    ].filter((f): f is string => Boolean(f))
    return {
      what: tx('paste.what', { vendor: tx(`presets.items.${preset}.label`) }),
      fields: filled,
      note: login.password ? undefined : tx('paste.noPassword'),
      undo: () => {
        setHostPreset(beforePreset)
        for (const key of [
          'name',
          'registry_host',
          'username',
          'password',
        ] as const) {
          setValue(key, before[key])
        }
      },
    }
  }

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      onDismiss?.()
      reset(defaultValues)
      setHostPreset(DEFAULT_PRESET)
      setAdvancedOpen(false)
      setRevealPassword(false)
      createCredential.reset()
    }
  }

  // A mistyped password shows now, not as a failed pull during a deploy.
  function testCreated(created: { id: string; name: string }) {
    // A promise, not mutate callbacks: an inline trigger unmounts once saved.
    testCredential.mutateAsync(created.id).then(
      () => {
        toast.add({
          title: tx('createdTest.ok', { name: created.name }),
          type: 'success',
        })
      },
      (error: Error) => {
        toast.add({
          title: tx('createdTest.failed', {
            name: created.name,
            error: error.message,
          }),
          type: 'error',
        })
      },
    )
  }

  function handleCreated(created: {
    id: string
    name: string
    registry_host: string
  }) {
    onCreated?.(created)
    handleOpenChange(false)
    toast.add({
      title: t('registryVendors.saved', { name: created.name }),
      type: 'success',
    })
    testCreated(created)
  }

  function signInWithGit(connectionId: string) {
    const { name, registry_host } = getValues()
    createCredential.mutate(
      {
        name: name.trim() || selectedPreset.name,
        registry_host,
        use_connection: connectionId,
      },
      { onSuccess: handleCreated },
    )
  }

  const onSubmit = handleSubmit((values) => {
    createCredential.mutate(
      {
        name: values.name.trim(),
        registry_host: values.registry_host.trim(),
        username: values.username.trim(),
        password: values.password,
        expires_at: values.expires_at
          ? new Date(
              endOfDayInstant(
                values.expires_at,
                getUserTimezone() || browserTimeZone(),
              ),
            ).toISOString()
          : undefined,
      },
      { onSuccess: handleCreated },
    )
  })

  const notConfigured =
    createCredential.isError &&
    createCredential.error instanceof ApiError &&
    createCredential.error.status === 501

  const generalError =
    createCredential.isError && !notConfigured
      ? createCredential.error.message
      : null

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        initialHost ? undefined : (
          <DialogTrigger render={<Button />}>{tx('dialog.add')}</DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        {notConfigured ? (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-2">
                <PackageGlassIcon className="size-5 text-muted-foreground" />
                {tx('dialog.add')}
              </DialogTitle>
            </ModalHeader>
            <Alert variant="destructive">
              <AlertTitle>{tx('dialog.notConfiguredTitle')}</AlertTitle>
              <AlertDescription>
                {tx('dialog.notConfiguredBody')}
              </AlertDescription>
            </Alert>
            <ModalFooter>
              <Button
                type="button"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                {tx('dialog.close')}
              </Button>
            </ModalFooter>
          </>
        ) : (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-2">
                <PackageGlassIcon className="size-5 text-muted-foreground" />
                {tx('dialog.add')}
              </DialogTitle>
              <DialogDescription>
                {tx('dialog.description')}
                {note ? (
                  <span className="mt-1 block text-foreground">{note}</span>
                ) : null}
              </DialogDescription>
            </ModalHeader>
            <form
              onSubmit={(e) => {
                // Submit events bubble through the portal to a host form.
                e.stopPropagation()
                void onSubmit(e)
              }}
            >
              <div className="mb-3">
                <PasteToFill
                  secret
                  label={tx('paste.label')}
                  accepts={tx('paste.accepts')}
                  placeholder="docker login ghcr.io -u name -p token"
                  parse={parseDockerLogin}
                  explain={(text) => {
                    const why = dockerLoginProblem(text)
                    return why ? tx(`paste.refused.${why}`) : null
                  }}
                  fill={fillFromLogin}
                />
              </div>
              <RecommendFirstShell
                bare
                label={tx('presets.label')}
                advancedOpen={advancedOpen}
                onAdvancedChange={setAdvancedOpen}
                advancedLabel={tx('presets.advanced')}
                onSubmit={() => undefined}
                recommended={
                  <>
                    <PresetCards
                      ariaLabel={tx('presets.label')}
                      className="grid-cols-2 sm:grid-cols-4 lg:grid-cols-4"
                      value={hostPreset}
                      onChange={(id) => {
                        handleHostPresetChange(id as RegistryHostPreset)
                      }}
                      cards={presetCards}
                    />
                    <GitTokenLogin
                      host={selectedPreset.host ?? ''}
                      brand={selectedPreset.brand ?? ''}
                      pending={createCredential.isPending}
                      onUse={signInWithGit}
                    />
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field>
                        <FieldLabel htmlFor="registry-credential-name">
                          {fields.label('name', 'Name')}
                        </FieldLabel>
                        <Input
                          id="registry-credential-name"
                          placeholder={tx('dialog.namePlaceholder')}
                          {...register('name')}
                        />
                        <FieldError errors={[formState.errors.name]} />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="registry-credential-username">
                          {fields.label('username', 'Username')}
                        </FieldLabel>
                        <Input
                          id="registry-credential-username"
                          autoComplete="off"
                          autoCapitalize="off"
                          spellCheck={false}
                          placeholder={tx(`username.${hostPreset}`, {
                            defaultValue: '',
                          })}
                          {...register('username')}
                        />
                        <FieldError errors={[formState.errors.username]} />
                      </Field>
                    </div>
                    {hostIsFixed ? null : (
                      <Field>
                        <FieldLabel htmlFor="registry-credential-host">
                          {fields.label('registry_host', 'Registry host')}
                        </FieldLabel>
                        <Input
                          id="registry-credential-host"
                          className="font-mono"
                          placeholder={
                            hostPreset === 'gar'
                              ? tx('dialog.garPlaceholder')
                              : selectedPreset.placeholder
                          }
                          {...register('registry_host')}
                        />
                        {selectedPreset.hint ? (
                          <FieldDescription>
                            {tx(`hint.${hostPreset}`)}
                          </FieldDescription>
                        ) : null}
                        <FieldError errors={[formState.errors.registry_host]} />
                      </Field>
                    )}
                    <Field>
                      <FieldLabel htmlFor="registry-credential-password">
                        {fields.label('password', 'Password (or access token)')}
                      </FieldLabel>
                      <div className="relative">
                        <Input
                          id="registry-credential-password"
                          type={revealPassword ? 'text' : 'password'}
                          className="pr-9 font-mono"
                          autoComplete="off"
                          {...register('password')}
                        />
                        <button
                          type="button"
                          onClick={() => {
                            setRevealPassword((v) => !v)
                          }}
                          aria-label={
                            revealPassword
                              ? tx('dialog.hideValue')
                              : tx('dialog.showValue')
                          }
                          aria-pressed={revealPassword}
                          className="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground hover:text-foreground"
                        >
                          {revealPassword ? (
                            <EyeOffGlassIcon className="size-5" />
                          ) : (
                            <EyeGlassIcon className="size-5" />
                          )}
                        </button>
                      </div>
                      <FieldError errors={[formState.errors.password]} />
                    </Field>
                    <ProbeCredentialButton
                      host={probeHost}
                      username={probeUser}
                      password={probePassword}
                    />
                    {generalError ? (
                      <Alert variant="destructive">
                        <TriangleAlertGlassIcon
                          className="text-tone-warning"
                          size="1.7em"
                        />
                        <AlertDescription>{generalError}</AlertDescription>
                      </Alert>
                    ) : null}
                  </>
                }
                advanced={
                  <div className="space-y-3">
                    {hostIsFixed ? (
                      <Field>
                        <FieldLabel htmlFor="registry-credential-host">
                          {fields.label('registry_host', 'Registry host')}
                        </FieldLabel>
                        <Input
                          id="registry-credential-host"
                          className="font-mono"
                          readOnly
                          placeholder={
                            hostPreset === 'gar'
                              ? tx('dialog.garPlaceholder')
                              : selectedPreset.placeholder
                          }
                          {...register('registry_host')}
                        />
                        <FieldError errors={[formState.errors.registry_host]} />
                      </Field>
                    ) : null}
                    <Field>
                      <FieldLabel htmlFor="registry-credential-expires-at">
                        {fields.label('expires_at', 'Expires (optional)')}
                      </FieldLabel>
                      <Input
                        id="registry-credential-expires-at"
                        type="date"
                        {...register('expires_at')}
                      />
                      <p className="text-xs text-muted-foreground">
                        {tx('dialog.expiresHelp', { name: displayName })}
                      </p>
                      <FieldError errors={[formState.errors.expires_at]} />
                    </Field>
                  </div>
                }
              />
              {/* Not ModalFooter: its portal would take the submit button out of the form. */}
              <div className="sticky bottom-0 -mx-4 mt-4 -mb-4 flex justify-end border-t border-foreground/10 bg-(--menu-solid) px-4 py-3">
                <Button type="submit" disabled={createCredential.isPending}>
                  {createCredential.isPending
                    ? tx('dialog.adding')
                    : tx('dialog.add')}
                </Button>
              </div>
            </form>
          </>
        )}
      </div>
    </ModalShell>
  )
}
