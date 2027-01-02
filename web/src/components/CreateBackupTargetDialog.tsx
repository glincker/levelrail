import { LoadError } from '@/components/LoadError'
import { Checkbox } from '@/components/ui/checkbox'
import { Fragment, Suspense, lazy, useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { PresetCards } from './schedule/PresetCards'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { z } from 'zod'
import i18n from 'i18next'
import {
  EyeGlassIcon,
  EyeOffGlassIcon,
  TriangleAlertGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { toast, toastAction } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import {
  useCreateBackupTarget,
  useSavedKey,
  useTestBackupTarget,
} from '../queries/backupTargets'
import { NasShareField } from './NasShareField'
import { useQuery } from '@tanstack/react-query'
import { backupTargetFieldsQueryOptions } from '../queries/fieldDescriptors'
import { DescriptorFields } from './DescriptorFields'
import { PROVIDER_LABEL } from './backupTargetProvider'
import { BackupProviderTile } from './BackupProviderTile'
import { R2BackupTargetDialog } from './R2BackupTargetDialog'
import { SavedKeyPicker } from './backups/SavedKeyPicker'
import {
  parseBucketUrl,
  presetBrand,
  presetForEndpoint,
  presetStorage,
  type BucketUrl,
} from './backups/targetPresets'
import { STORAGE_PRESET_LABEL } from '../lib/storageProviders'
import { PasteToFill, type PasteFilled } from './forms/PasteToFill'
import { usePasteT } from './forms/usePasteT'
import type {
  BackupProvider,
  BackupTarget,
  CreateBackupTargetRequest,
} from '../types/backupTarget'
import { DestinationActions } from './backups/destination/DestinationActions'
import { DestinationTest } from './backups/destination/DestinationTest'
import { useDestinationCheck } from './backups/destination/useDestinationCheck'

// SFTP and share helpers load on demand, to keep the page chunk in budget.
const NasGuide = lazy(() =>
  import('./NasGuide').then((m) => ({ default: m.NasGuide })),
)
const ConnectCloudDriveDialog = lazy(() =>
  import('./backups/ConnectCloudDriveDialog').then((m) => ({
    default: m.ConnectCloudDriveDialog,
  })),
)
const SftpHostKeyCheck = lazy(() =>
  import('./SftpHostKeyCheck').then((m) => ({ default: m.SftpHostKeyCheck })),
)

// Mirrors validateCreateBackupTargetRequest (internal/api/
// backup_targets.go) so an obviously-invalid submission never round-
// trips to the server just to bounce back a 400: name, bucket, and both
// credential fields are always required; endpoint is required only for
// r2/custom (aws never needs one, since AWS S3 has a well-known
// endpoint scheme the control plane fills in itself). This is
// client-side fast feedback only, same reasoning createDatabaseSchema's
// own comment gives elsewhere: the real request still goes out on
// submit and the real response is what onSubmit below shows.

// Providers that sign in with no access key of their own.
function keyless(provider: string): boolean {
  return provider === 'local' || provider === 'share'
}

// A saved key stands in for the typed pair, so neither field is required.
function needsNoTypedKey(v: { provider: string; use_connection?: string }) {
  return keyless(v.provider) || Boolean(v.use_connection)
}

// Shape only, the server parses the certificates.
function isPem(bundle: string): boolean {
  return /^(\s*-----BEGIN CERTIFICATE-----[A-Za-z0-9+/=\s]+-----END CERTIFICATE-----)+\s*$/.test(
    bundle,
  )
}

const createBackupTargetSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, { error: () => i18n.t('backups:createDialog.nameRequired') }),
    provider: z.enum([
      'aws',
      'r2',
      'custom',
      'azure',
      'local',
      'webdav',
      'sftp',
      'share',
    ]),
    bucket: z.string().trim(),
    share_id: z.string().optional(),
    region: z.string().trim().optional(),
    endpoint: z.string().trim().optional(),
    access_key_id: z.string().trim().optional(),
    use_connection: z.string().optional(),
    secret_access_key: z.string().optional(),
    auth: z.enum(['password', 'key']),
    incremental_volumes: z.boolean(),
    private_key: z.string().optional(),
    private_key_passphrase: z.string().optional(),
    host_key: z.string().optional(),
    host_key_confirmed: z.boolean(),
    ca_bundle: z.string().optional(),
  })
  .refine((v) => v.provider === 'share' || v.bucket !== '', {
    error: () => i18n.t('backups:createDialog.bucketRequired'),
    path: ['bucket'],
  })
  .refine((v) => v.provider !== 'share' || (v.share_id ?? '') !== '', {
    error: () => i18n.t('backups:createDialog.shareRequired'),
    path: ['share_id'],
  })
  .refine((v) => needsNoTypedKey(v) || (v.access_key_id ?? '') !== '', {
    error: () => i18n.t('backups:createDialog.accessKeyRequired'),
    path: ['access_key_id'],
  })
  .refine(
    (v) =>
      needsNoTypedKey(v) ||
      (v.provider === 'sftp' && v.auth === 'key') ||
      (v.secret_access_key ?? '') !== '',
    {
      error: () => i18n.t('backups:createDialog.secretKeyRequired'),
      path: ['secret_access_key'],
    },
  )
  .refine(
    (v) =>
      v.provider !== 'sftp' ||
      v.auth !== 'key' ||
      (v.private_key ?? '').trim() !== '',
    {
      error: () => i18n.t('backups:createDialog.privateKeyRequired'),
      path: ['private_key'],
    },
  )
  .refine(
    (v) =>
      v.provider !== 'sftp' ||
      ((v.host_key ?? '') !== '' && v.host_key_confirmed),
    {
      error: () => i18n.t('backups:createDialog.hostKeyRequired'),
      path: ['host_key'],
    },
  )
  .refine((v) => v.provider !== 'sftp' || !v.bucket.split('/').includes('..'), {
    error: () => i18n.t('backups:createDialog.pathDotDot'),
    path: ['bucket'],
  })
  .refine((v) => !keyless(v.provider) || !v.bucket.split('/').includes('..'), {
    error: () => i18n.t('backups:createDialog.pathInsideRoot'),
    path: ['bucket'],
  })
  .refine(
    (values) =>
      values.provider === 'aws' ||
      values.provider === 'azure' ||
      keyless(values.provider) ||
      (values.endpoint ?? '').length > 0,
    {
      error: () => i18n.t('backups:createDialog.endpointRequired'),
      path: ['endpoint'],
    },
  )
  .superRefine((v, ctx) => {
    if (v.provider === 'webdav' && v.ca_bundle?.trim() && !isPem(v.ca_bundle))
      ctx.addIssue({
        code: 'custom',
        path: ['ca_bundle'],
        message: i18n.t('formChecks:dav.pem'),
      })
  })
  .superRefine((v, ctx) => {
    if (v.provider !== 'aws' && v.provider !== 'r2' && v.provider !== 'custom')
      return
    const issue = (path: string, key: string) =>
      ctx.addIssue({
        code: 'custom',
        path: [path],
        message: i18n.t(`formChecks:${key}`),
      })
    if (v.endpoint && !/^https?:\/\/[^/\s]+/i.test(v.endpoint))
      issue('endpoint', 's3.endpoint')
    if (/[/:\s]/.test(v.bucket)) issue('bucket', 's3.bucket')
  })

type CreateBackupTargetFormValues = z.infer<typeof createBackupTargetSchema>

const defaultValues: CreateBackupTargetFormValues = {
  name: '',
  provider: 'aws',
  bucket: '',
  region: '',
  endpoint: '',
  access_key_id: '',
  secret_access_key: '',
  use_connection: '',
  auth: 'password',
  private_key: '',
  private_key_passphrase: '',
  host_key: '',
  host_key_confirmed: false,
  ca_bundle: '',
  share_id: '',
  incremental_volumes: false,
}

// One tile per provider that is set up with details typed here; cloud drives sign in instead.
const TILE_PROVIDERS = [
  'aws',
  'r2',
  'custom',
  'azure',
  'local',
  'share',
  'sftp',
  'webdav',
] as const

const ENDPOINT_PLACEHOLDER: Record<BackupProvider, string> = {
  aws: '',
  r2: 'https://<account-id>.r2.cloudflarestorage.com',
  custom: 'https://s3.example.com',
  azure: 'https://account.blob.core.windows.net',
  local: '',
  webdav: 'https://cloud.example.com/remote.php/dav/files/me',
  sftp: 'backup.example.com:22',
  share: '',
  // Cloud drives are connected by their own sign-in dialog.
  gdrive: '',
  dropbox: '',
  onedrive: '',
}

function buildRequest(
  values: CreateBackupTargetFormValues,
  incrementalAllowed: boolean,
): CreateBackupTargetRequest {
  const sftpCredentials =
    values.provider === 'sftp'
      ? {
          host_key: values.host_key ?? '',
          ...(values.auth === 'key'
            ? {
                private_key: values.private_key ?? '',
                ...(values.private_key_passphrase
                  ? { private_key_passphrase: values.private_key_passphrase }
                  : {}),
              }
            : {}),
        }
      : {}
  return {
    ...sftpCredentials,
    ...(values.incremental_volumes && incrementalAllowed
      ? { incremental_volumes: true }
      : {}),
    name: values.name.trim(),
    provider: values.provider,
    ...(values.provider === 'share' ? { share_id: values.share_id } : {}),
    bucket: values.bucket.trim(),
    ...(!keyless(values.provider) &&
    values.provider !== 'sftp' &&
    values.provider !== 'azure' &&
    values.provider !== 'webdav' &&
    values.region?.trim()
      ? { region: values.region.trim() }
      : {}),
    ...(values.provider !== 'aws' &&
    !keyless(values.provider) &&
    values.endpoint?.trim()
      ? { endpoint: values.endpoint.trim() }
      : {}),
    ...(values.provider === 'webdav' && values.ca_bundle?.trim()
      ? { ca_bundle: values.ca_bundle.trim() + '\n' }
      : {}),
    ...(values.use_connection ? { use_connection: values.use_connection } : {}),
    access_key_id: needsNoTypedKey(values)
      ? ''
      : (values.access_key_id ?? '').trim(),
    secret_access_key:
      needsNoTypedKey(values) ||
      (values.provider === 'sftp' && values.auth === 'key')
        ? ''
        : (values.secret_access_key ?? ''),
  }
}

// Connects a new S3-compatible bucket as a backup destination. POST
// /api/v1/backup-targets (handleCreateBackupTarget) requires
// write:sensitive, same ability PUT /apps/{name}/secrets/{key} needs:
// nothing here hides or disables the trigger based on the current
// session's abilities though, matching how the rest of the dashboard
// handles ability-gated actions (queries/nodes.ts's own comment: the
// dashboard's session is never scoped down, a 403 is a real, surfaced
// error, not something the UI pre-empts by hiding buttons).
export function CreateBackupTargetDialog({
  onBackUpHere,
  triggerLabel,
  onCreated,
}: Readonly<{
  /** Lets a wizard pick the new destination straight away. */
  onCreated?: (target: BackupTarget) => void
  /** Replaces the default text of the button that opens the dialog. */
  triggerLabel?: string
  /** Offered on the tested toast; pages that already show a schedule form omit it. */
  onBackUpHere?: () => void
}> = {}) {
  const { t: tKey } = useTranslation()
  // Keys come from the server registry, so they cannot be checked at compile time.
  const t = tKey as (key: string) => string
  // formChecks is listed so the schema's validation messages are loaded.
  const { t: tb } = useTranslation(['backups', 'formChecks'])
  const tPreset = useUntypedNamespaceT('backups')
  const fieldSet = useQuery({
    ...backupTargetFieldsQueryOptions(),
    retry: false,
  })
  const descriptorSet = fieldSet.data
  const [open, setOpen] = useState(false)
  const [revealSecret, setRevealSecret] = useState(false)
  const createBackupTarget = useCreateBackupTarget()
  const formId = useId()
  const testTarget = useTestBackupTarget()
  const {
    control,
    register,
    handleSubmit,
    formState,
    reset,
    setValue,
    getValues,
    watch,
  } = useForm<CreateBackupTargetFormValues>({
    resolver: zodResolver(createBackupTargetSchema),
    defaultValues,
  })
  const tp = usePasteT()
  const watchedProvider = watch('provider')
  // The server rejects these without an endpoint, so it is not shown as optional.
  const needsEndpoint = watchedProvider === 'r2' || watchedProvider === 'custom'
  const descriptors = (descriptorSet?.fields ?? []).map((f) =>
    f.key === 'endpoint' && needsEndpoint ? { ...f, required: true } : f,
  )
  const keyPreset =
    watchedProvider === 'aws' || watchedProvider === 'r2'
      ? watchedProvider
      : watchedProvider === 'custom'
        ? presetForEndpoint(watch('endpoint') ?? '')
        : null
  const {
    data: savedKeys,
    useConnection,
    setPicked,
  } = useSavedKey(open && keyPreset ? presetStorage(keyPreset) : null)
  // A pick made for another storage must not follow a provider or endpoint change.
  const connection = savedKeys?.candidates.some((c) => c.ref === useConnection)
    ? useConnection
    : ''
  useEffect(() => {
    setValue('use_connection', connection, {
      shouldValidate: formState.isSubmitted,
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connection])
  const formValues = Object.fromEntries(
    Object.entries(watch()).map(([k, v]) => [
      k,
      typeof v === 'string' ? v : '',
    ]),
  )
  // Incremental is left out of the test: it changes nothing about reaching the destination.
  const draft = createBackupTargetSchema.safeParse({
    ...watch(),
    name: watch('name') || 'check',
  })
  const draftRequest = draft.success ? buildRequest(draft.data, false) : null
  const check = useDestinationCheck(draftRequest)
  const errorMessages: Record<string, string | undefined> = {
    ...check.fieldErrors,
    ...Object.fromEntries(
      Object.entries(formState.errors).map(([k, e]) => [k, e.message]),
    ),
  }

  function setField(key: string, value: string) {
    setValue(key as keyof CreateBackupTargetFormValues, value, {
      shouldValidate: formState.isSubmitted,
    })
  }

  function fillFromBucketUrl(url: BucketUrl): PasteFilled {
    const before = getValues()
    const provider =
      url.preset === 'aws' || url.preset === 'r2' ? url.preset : 'custom'
    const name = before.name || url.bucket
    setValue('provider', provider)
    setValue('endpoint', url.endpoint)
    if (url.bucket) setField('bucket', url.bucket)
    if (url.region) setField('region', url.region)
    if (name !== before.name) setField('name', name)
    const filled = [
      'provider',
      url.endpoint && 'endpoint',
      url.bucket && 'bucket',
      url.region && 'region',
      name !== before.name && 'name',
    ].filter((f): f is string => Boolean(f))
    return {
      what: tp('bucket.what', { provider: STORAGE_PRESET_LABEL[url.preset] }),
      fields: filled.map((f) => tp(`field.${f}`)),
      undo: () => {
        for (const key of [
          'provider',
          'endpoint',
          'bucket',
          'region',
          'name',
        ] as const) {
          setValue(key, before[key])
        }
      },
    }
  }

  // Shown before anything is applied, so typed values change only on the click.
  function splitOffer(endpoint: string) {
    const url = parseBucketUrl(endpoint)
    if (!url?.bucket) return null
    return (
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <p className="min-w-0 break-all">
          {tp('bucket.preview', {
            provider: STORAGE_PRESET_LABEL[url.preset],
            endpoint: url.endpoint || '-',
            bucket: url.bucket,
            region: url.region || '-',
          })}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            fillFromBucketUrl(url)
          }}
        >
          {tp('bucket.split')}
        </Button>
      </div>
    )
  }

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset(defaultValues)
      setRevealSecret(false)
      setPicked(null)
      createBackupTarget.reset()
    }
  }

  // Endpoint is only ever meaningful for r2/custom (aws must omit it
  // entirely per validateCreateBackupTargetRequest's own check), so
  // switching back to aws clears whatever was typed rather than leaving
  // a stale value that onSubmit would just have to strip anyway.
  useEffect(() => {
    if (watchedProvider === 'aws' || keyless(watchedProvider)) {
      setValue('endpoint', '')
    }
    setValue('host_key', '')
    setValue('host_key_confirmed', false)
    setPicked(null)
    // Only reacting to the provider field's own value, not to setValue's
    // identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [watchedProvider])

  // Over SFTP restic can only sign in with a key that has no passphrase.
  const incrementalAllowed =
    watchedProvider !== 'azure' &&
    watchedProvider !== 'webdav' &&
    (watchedProvider !== 'sftp' ||
      (watch('auth') === 'key' && !watch('private_key_passphrase')))

  // A wrong key or bucket shows now, not at the first backup. NAS types are proven by a real write.
  function testCreated(
    created: { id: string; name: string },
    provider: BackupProvider,
  ) {
    const nas =
      provider === 'share' || provider === 'sftp' || provider === 'webdav'
    // A promise, not mutate callbacks: an inline trigger unmounts once saved.
    testTarget.mutateAsync(created.id).then(
      () => {
        toast.add({
          title: tb(nas ? 'nasTarget.testOk' : 'createdTest.ok', {
            name: created.name,
          }),
          type: 'success',
          actionProps: onBackUpHere
            ? toastAction(tb('createdTest.backUpHere'), onBackUpHere)
            : undefined,
        })
      },
      (error: Error) => {
        toast.add({
          title: tb(nas ? 'nasTarget.testFailed' : 'createdTest.failed', {
            name: created.name,
            error: error.message,
          }),
          type: 'error',
        })
      },
    )
  }

  function createTarget(values: CreateBackupTargetFormValues) {
    createBackupTarget.mutate(buildRequest(values, incrementalAllowed), {
      onSuccess: (created) => {
        handleOpenChange(false)
        toast.add({
          title: tb('createDialog.connected', { name: created.name }),
          type: 'success',
        })
        testCreated(created, values.provider)
        onCreated?.(created)
      },
    })
  }

  // Enter on an untested form tests it instead of saving.
  const onSubmit = handleSubmit((values) => {
    if (!check.passed) check.run()
    else createTarget(values)
  })

  function runTest() {
    if (draftRequest) check.run()
    // Shows each missing detail under its field.
    else void handleSubmit(() => undefined)()
  }

  const notConfigured =
    createBackupTarget.isError &&
    createBackupTarget.error instanceof ApiError &&
    createBackupTarget.error.status === 501

  const generalError =
    createBackupTarget.isError && !notConfigured
      ? createBackupTarget.error.message
      : null

  return (
    <>
      <Button
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        {triggerLabel ?? tb('createDialog.connectBucket')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="md"
        logo={<UploadGlassIcon className="size-5 text-muted-foreground" />}
        title={tb('createDialog.connectBucket')}
        subtitle={notConfigured ? undefined : tb('createDialog.subtitle')}
      >
        {notConfigured ? (
          <>
            {/* A server configuration gap: no different submission fixes it,
                so the form is replaced instead of inviting a retry. */}
            <Alert variant="destructive">
              <AlertTitle>{tb('createDialog.notConfiguredTitle')}</AlertTitle>
              <AlertDescription>
                {tb('createDialog.notConfiguredBody')}
              </AlertDescription>
            </Alert>
            <ModalFooter>
              <Button
                type="button"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                {tb('createDialog.close')}
              </Button>
            </ModalFooter>
          </>
        ) : (
          <form
            id={formId}
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            className="space-y-4"
          >
            <PasteToFill
              label={tp('bucket.label')}
              accepts={tp('bucket.accepts')}
              placeholder="https://my-bucket.s3.eu-central-1.amazonaws.com"
              parse={parseBucketUrl}
              fill={fillFromBucketUrl}
            />
            {fieldSet.isError && !descriptorSet ? (
              <LoadError
                error={fieldSet.error}
                onRetry={() => void fieldSet.refetch()}
              />
            ) : descriptors.length === 0 ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {tb('createDialog.fieldsFailed')}
                </AlertDescription>
              </Alert>
            ) : (
              <DescriptorFields
                fields={descriptors}
                values={formValues}
                idPrefix="backup-target"
                optionalLabel={tb('createDialog.optional')}
                errors={errorMessages}
                onChange={setField}
                fieldExtra={(f) =>
                  f.key === 'endpoint' && needsEndpoint
                    ? splitOffer(watch('endpoint') ?? '')
                    : null
                }
                placeholder={(f) =>
                  f.key === 'endpoint' && f.id === 's3.endpoint'
                    ? ENDPOINT_PLACEHOLDER[watchedProvider]
                    : undefined
                }
                labelAdornment={(f) =>
                  f.key === 'endpoint' ? (
                    <BackupProviderTile
                      provider={watchedProvider}
                      endpoint={watch('endpoint')}
                      label={PROVIDER_LABEL[watchedProvider]}
                    />
                  ) : null
                }
                renderField={(f) => {
                  // The dialog has one optional region input for every S3 style provider.
                  if (f.id === 'custom.region') return null
                  if (f.id === 'provider') {
                    return (
                      <Field key={f.id}>
                        <FieldLabel>{t(f.label_key)}</FieldLabel>
                        <PresetCards
                          ariaLabel={tPreset('providerPresets.label')}
                          className="grid-cols-2 sm:grid-cols-4 lg:grid-cols-4"
                          value={watchedProvider}
                          onChange={(id) => {
                            setValue(
                              'provider',
                              id as CreateBackupTargetFormValues['provider'],
                            )
                          }}
                          cards={TILE_PROVIDERS.map((id) => ({
                            id,
                            label: tPreset(`providerPresets.${id}.label`),
                            caption: tPreset(`providerPresets.${id}.caption`),
                            icon: (
                              <BackupProviderTile
                                provider={id}
                                label={PROVIDER_LABEL[id]}
                              />
                            ),
                          }))}
                        />
                        {watchedProvider === 'r2' ? (
                          <R2BackupTargetDialog
                            onCreated={() => {
                              handleOpenChange(false)
                            }}
                          />
                        ) : null}
                        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                          <span>{tb('destinationTest.cloudDrive')}</span>
                          <Suspense fallback={null}>
                            <ConnectCloudDriveDialog />
                          </Suspense>
                        </div>
                      </Field>
                    )
                  }
                  if (f.id === 'share.share_id') {
                    return (
                      <NasShareField
                        key={f.id}
                        label={t(f.label_key)}
                        value={watch('share_id') ?? ''}
                        error={formState.errors.share_id?.message}
                        onChange={(id) => {
                          setValue('share_id', id, {
                            shouldValidate: formState.isSubmitted,
                          })
                        }}
                      />
                    )
                  }
                  if (f.id === 'sftp.auth') {
                    return (
                      <Field key={f.id}>
                        <FieldLabel htmlFor="backup-target-auth">
                          {t(f.label_key)}
                        </FieldLabel>
                        <Controller
                          control={control}
                          name="auth"
                          render={({ field }) => (
                            <Select
                              value={field.value}
                              onValueChange={field.onChange}
                            >
                              <SelectTrigger
                                id="backup-target-auth"
                                className="w-full"
                              >
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                {(f.options ?? []).map((option) => (
                                  <SelectItem key={option} value={option}>
                                    {tb(
                                      option === 'key'
                                        ? 'sftpTarget.authKey'
                                        : 'sftpTarget.authPassword',
                                    )}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          )}
                        />
                      </Field>
                    )
                  }
                  if (f.id === 'sftp.host_key') {
                    return (
                      <div key={f.id} className="space-y-2">
                        <Suspense fallback={null}>
                          <SftpHostKeyCheck
                            endpoint={watch('endpoint') ?? ''}
                            hostKey={watch('host_key') ?? ''}
                            confirmed={watch('host_key_confirmed')}
                            onHostKey={(key) => {
                              setValue('host_key', key, {
                                shouldValidate: true,
                              })
                            }}
                            onConfirmed={(ok) => {
                              setValue('host_key_confirmed', ok, {
                                shouldValidate: true,
                              })
                            }}
                          />
                        </Suspense>
                        <FieldError>{errorMessages.host_key}</FieldError>
                      </div>
                    )
                  }
                  if (f.id === 's3.access_key_id' && savedKeys && keyPreset) {
                    return (
                      <Fragment key={f.id}>
                        <SavedKeyPicker
                          data={savedKeys}
                          brand={presetBrand(keyPreset)}
                          value={connection}
                          onChange={setPicked}
                        />
                        {connection ? null : (
                          <DescriptorFields
                            fields={[f]}
                            values={formValues}
                            idPrefix="backup-target"
                            errors={errorMessages}
                            onChange={setField}
                          />
                        )}
                      </Fragment>
                    )
                  }
                  if (f.id === 's3.secret_access_key') {
                    if (connection) return null
                    return (
                      <Field key={f.id}>
                        <FieldLabel htmlFor="backup-target-s3-secret_access_key">
                          {t(f.label_key)}
                        </FieldLabel>
                        <div className="relative">
                          <Input
                            id="backup-target-s3-secret_access_key"
                            type={revealSecret ? 'text' : 'password'}
                            className="pr-9 font-mono"
                            autoComplete="off"
                            {...register('secret_access_key')}
                          />
                          <button
                            type="button"
                            onClick={() => {
                              setRevealSecret((v) => !v)
                            }}
                            aria-label={
                              revealSecret
                                ? tb('createDialog.hideValue')
                                : tb('createDialog.showValue')
                            }
                            aria-pressed={revealSecret}
                            className="absolute inset-y-0 right-0 flex w-9 items-center justify-center text-muted-foreground hover:text-foreground"
                          >
                            {revealSecret ? (
                              <EyeOffGlassIcon className="size-5" />
                            ) : (
                              <EyeGlassIcon className="size-5" />
                            )}
                          </button>
                        </div>
                        <FieldError>
                          {errorMessages.secret_access_key}
                        </FieldError>
                      </Field>
                    )
                  }
                  return undefined
                }}
              />
            )}

            {watchedProvider === 'share' || watchedProvider === 'sftp' ? (
              <Suspense fallback={null}>
                <NasGuide sftp={watchedProvider === 'sftp'} />
              </Suspense>
            ) : null}

            {incrementalAllowed ? (
              <Field orientation="horizontal">
                <Controller
                  control={control}
                  name="incremental_volumes"
                  render={({ field }) => (
                    <Checkbox
                      id="backup-target-incremental"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
                <FieldLabel htmlFor="backup-target-incremental">
                  {t('settings:backupTargetsPage.incremental.createLabel')}
                </FieldLabel>
              </Field>
            ) : null}

            {generalError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{generalError}</AlertDescription>
              </Alert>
            ) : null}
            <DestinationTest check={check} />
            <ModalFooter>
              <DestinationActions
                check={check}
                ready={draftRequest !== null}
                onTest={runTest}
                saving={createBackupTarget.isPending}
                saveLabel={tb('createDialog.connectBucket')}
                savingLabel={tb('createDialog.connecting')}
                onSaveAnyway={() => void handleSubmit(createTarget)()}
                formId={formId}
              />
            </ModalFooter>
          </form>
        )}
      </ModalShell>
    </>
  )
}
