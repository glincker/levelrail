import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { UploadGlassIcon } from '@thesvg/ui-react'
import { ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import { ProbeSteps } from './StorageTestResultDialog'
import {
  useCheckStorageDestination,
  useCreateStorageDestination,
  useStorageProviders,
  useTestStorageDestination,
} from '../queries/storage'
import { BrandTile } from './BrandLogoBadge'
import { SavedConnectionTest } from './SavedConnectionTest'
import { useSavedKey } from '../queries/backupTargets'
import { SavedKeyPicker } from './backups/SavedKeyPicker'
import { presetStorage, type PresetId } from './backups/targetPresets'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { STORAGE_PRESET_LABEL } from '../lib/storageProviders'
import { storagePresetBrand } from '../lib/providerBrands'
import type { StoragePreset } from '../types/storage'
import {
  parseStoragePaste,
  planStoragePaste,
  type StoragePaste,
} from './backups/storagePaste'
import { PasteToFill, type PasteFilled } from './forms/PasteToFill'
import { usePasteT } from './forms/usePasteT'

interface FormState {
  name: string
  preset: StoragePreset
  bucket: string
  region: string
  endpoint: string
  accountId: string
  accessKeyId: string
  secretAccessKey: string
  virtualHosted: boolean
  verify: boolean
}

const DEFAULT_PRESET: StoragePreset = 'aws'
const PRIMARY_PRESETS: StoragePreset[] = ['aws', 'r2', 'b2', 'minio', 'custom']

const EMPTY: FormState = {
  name: DEFAULT_PRESET,
  preset: DEFAULT_PRESET,
  bucket: '',
  region: 'us-east-1',
  endpoint: '',
  accountId: '',
  accessKeyId: '',
  secretAccessKey: '',
  virtualHosted: false,
  verify: true,
}

const ENDPOINT_HINT: Partial<Record<StoragePreset, string>> = {
  minio: 'https://minio.example.com:9000',
  custom: 'https://s3.example.com',
}

const REGION_HINT: Partial<Record<StoragePreset, string>> = {
  aws: 'us-east-1',
  b2: 'us-west-004',
  wasabi: 'us-east-1',
}

// Passing open lets a form host the dialog itself, without its trigger button.
export function CreateStorageDestinationDialog({
  open: hostOpen,
  onOpenChange,
  onCreated,
}: {
  open?: boolean
  onOpenChange?: (open: boolean) => void
  onCreated?: (id: string) => void
} = {}) {
  const { t } = useTranslation('settings')
  const tx = useUntypedNamespaceT('connectSetup')
  const tp = usePasteT()
  const [ownOpen, setOwnOpen] = useState(false)
  const open = hostOpen ?? ownOpen
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [form, setForm] = useState<FormState>(EMPTY)
  const { data: providers } = useStorageProviders()
  const create = useCreateStorageDestination()
  const test = useTestStorageDestination()
  const check = useCheckStorageDestination()
  const [saved, setSaved] = useState<{ id: string; name: string } | null>(null)
  const [testError, setTestError] = useState<string | null>(null)
  const provider = providers.find((p) => p.id === form.preset)
  const savedKey = useSavedKey(
    open ? presetStorage(form.preset as PresetId) : null,
  )
  const connection = savedKey.data?.candidates.some(
    (c) => c.ref === savedKey.useConnection,
  )
    ? savedKey.useConnection
    : ''

  function set<K extends keyof FormState>(key: K, value: FormState[K]) {
    setForm((prev) => ({ ...prev, [key]: value }))
  }

  function handlePresetChange(next: StoragePreset) {
    savedKey.setPicked(null)
    const nextProvider = providers.find((p) => p.id === next)
    setForm((prev) => ({
      ...prev,
      preset: next,
      // Only replace the suggested name and region while the operator has not typed their own.
      name: prev.name === '' || prev.name === prev.preset ? next : prev.name,
      region:
        prev.region === '' || prev.region === (REGION_HINT[prev.preset] ?? '')
          ? (nextProvider?.default_region ?? REGION_HINT[next] ?? '')
          : prev.region,
    }))
  }

  // A paste for a provider this server does not offer is refused, so nothing changes.
  const parsePaste = (text: string) => {
    const paste = parseStoragePaste(text)
    return paste && planStoragePaste(paste, providers) ? paste : null
  }

  function fillFromPaste(paste: StoragePaste): PasteFilled {
    const before = form
    const beforeConnection = connection
    const plan = planStoragePaste(paste, providers)
    const values = plan?.values ?? {}
    if (plan?.preset) handlePresetChange(plan.preset)
    // Typed keys replace a preselected saved key, or they would be ignored.
    if (values.accessKeyId || values.secretAccessKey) savedKey.setPicked('')
    setForm((prev) => ({ ...prev, ...values }))
    const filled = [
      plan?.preset && 'provider',
      values.bucket && 'bucket',
      values.region && 'region',
      values.endpoint && 'endpoint',
      values.accountId && 'accountId',
      values.accessKeyId && 'accessKey',
      values.secretAccessKey && 'secretKey',
    ].filter((f): f is string => Boolean(f))
    return {
      what: paste.url
        ? tp('bucket.what', {
            provider: STORAGE_PRESET_LABEL[paste.url.preset],
          })
        : tp('storage.what'),
      fields: filled.map((f) => tp(`field.${f}`)),
      undo: () => {
        setForm(before)
        savedKey.setPicked(beforeConnection)
      },
    }
  }

  const presetCard = (id: StoragePreset): PresetCard => {
    const label =
      STORAGE_PRESET_LABEL[id] ||
      providers.find((p) => p.id === id)?.label ||
      id
    return {
      id,
      label,
      caption: tx(`storage.caption.${id}`, { defaultValue: '' }),
      icon: <BrandTile name={storagePresetBrand(id)} label={label} size="xs" />,
    }
  }
  const available = new Set(providers.map((p) => p.id))
  const cards = [
    ...PRIMARY_PRESETS.filter((id) => available.has(id)),
    ...providers.map((p) => p.id).filter((id) => !PRIMARY_PRESETS.includes(id)),
  ].map(presetCard)
  const showRegion = Boolean(provider?.needs_region || provider?.default_region)

  function handleOpenChange(next: boolean) {
    setOwnOpen(next)
    onOpenChange?.(next)
    if (!next) {
      setForm(EMPTY)
      setAdvancedOpen(false)
      create.reset()
      check.reset()
      setSaved(null)
      setTestError(null)
    }
  }

  const missing =
    form.name.trim() === '' ||
    form.bucket.trim() === '' ||
    (!connection &&
      (form.accessKeyId.trim() === '' || form.secretAccessKey === '')) ||
    (provider?.needs_account_id === true && form.accountId.trim() === '') ||
    (provider?.needs_region === true &&
      form.region.trim() === '' &&
      !provider.default_region) ||
    (provider?.needs_endpoint === true && form.endpoint.trim() === '')

  function runTest(target: { id: string; name: string }) {
    setTestError(null)
    test.mutate(target.id, {
      onSuccess: (res) => {
        if (!res.ok) {
          setTestError(res.message ?? res.reason ?? '')
          return
        }
        handleOpenChange(false)
        toast.add({
          title: t('createStorage.connected', { name: target.name }),
          type: 'success',
        })
      },
      onError: (err) => {
        setTestError(err.message)
      },
    })
  }

  function request() {
    return {
      name: form.name.trim(),
      preset: form.preset,
      bucket: form.bucket.trim(),
      ...(form.region.trim() ? { region: form.region.trim() } : {}),
      ...(form.endpoint.trim() ? { endpoint: form.endpoint.trim() } : {}),
      ...(form.accountId.trim() ? { account_id: form.accountId.trim() } : {}),
      ...(form.virtualHosted ? { path_style: false } : {}),
      ...(connection
        ? { use_connection: connection }
        : {
            access_key_id: form.accessKeyId.trim(),
            secret_access_key: form.secretAccessKey,
          }),
      verify: form.verify,
    }
  }

  const checked =
    check.variables &&
    JSON.stringify(check.variables) === JSON.stringify(request())

  function submit() {
    create.mutate(request(), {
      onSuccess: (created) => {
        setSaved({ id: created.id, name: created.name })
        onCreated?.(created.id)
        runTest(created)
      },
    })
  }

  const notConfigured =
    create.error instanceof ApiError && create.error.status === 501

  return (
    <>
      {hostOpen === undefined ? (
        <Button
          onClick={() => {
            handleOpenChange(true)
          }}
        >
          {t('createStorage.addButton')}
        </Button>
      ) : null}
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="md"
        title={
          <span className="flex items-center gap-2">
            <UploadGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            {t('createStorage.title')}
          </span>
        }
        subtitle={t('createStorage.subtitle')}
        focusBody
      >
        <div className="grid gap-4">
          {saved ? (
            <SavedConnectionTest
              error={testError}
              pending={test.isPending}
              labels={{
                testing: t('savedTest.testing', { name: saved.name }),
                failed: t('savedTest.failed', { name: saved.name }),
                retry: t('savedTest.retry'),
                close: t('savedTest.close'),
              }}
              onRetry={() => {
                runTest(saved)
              }}
              onClose={() => {
                handleOpenChange(false)
              }}
            />
          ) : null}
          <form
            hidden={saved !== null}
            onSubmit={(e) => {
              e.preventDefault()
              if (!missing) submit()
            }}
          >
            <div className="mb-4">
              <PasteToFill
                secret
                label={tp('storage.label')}
                accepts={tp('storage.accepts')}
                placeholder="AWS_ACCESS_KEY_ID=..."
                parse={parsePaste}
                fill={fillFromPaste}
              />
            </div>
            <RecommendFirstShell
              bare
              label={tx('storage.label')}
              advancedOpen={advancedOpen}
              onAdvancedChange={setAdvancedOpen}
              advancedLabel={tx('storage.advanced')}
              onSubmit={() => undefined}
              recommended={
                <>
                  <PresetCards
                    ariaLabel={tx('storage.label')}
                    className="grid-cols-3 sm:grid-cols-5 lg:grid-cols-5"
                    value={form.preset}
                    onChange={(id) => {
                      handlePresetChange(id as StoragePreset)
                    }}
                    cards={cards}
                  />
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field>
                      <FieldLabel htmlFor="storage-name">
                        {t('createStorage.name')}
                      </FieldLabel>
                      <Input
                        id="storage-name"
                        placeholder={t('createStorage.namePlaceholder')}
                        value={form.name}
                        onChange={(e) => {
                          set('name', e.target.value)
                        }}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="storage-bucket">
                        {t('createStorage.bucket')}
                      </FieldLabel>
                      <Input
                        id="storage-bucket"
                        value={form.bucket}
                        onChange={(e) => {
                          set('bucket', e.target.value)
                        }}
                      />
                    </Field>
                  </div>
                  {provider?.needs_account_id ? (
                    <Field>
                      <FieldLabel htmlFor="storage-account">
                        {t(`storageDestinations.accountLabel.${form.preset}`, {
                          defaultValue: t(
                            'storageDestinations.accountLabel.default',
                          ),
                        })}
                      </FieldLabel>
                      <Input
                        id="storage-account"
                        className="font-mono"
                        value={form.accountId}
                        onChange={(e) => {
                          set('accountId', e.target.value)
                        }}
                      />
                      {form.preset === 'r2' ? (
                        <FieldDescription>
                          {t('createStorage.endpointBecomes')}
                        </FieldDescription>
                      ) : null}
                    </Field>
                  ) : null}
                  {provider?.needs_endpoint ? (
                    <Field>
                      <FieldLabel htmlFor="storage-endpoint">
                        {t('createStorage.endpoint')}
                      </FieldLabel>
                      <Input
                        id="storage-endpoint"
                        placeholder={ENDPOINT_HINT[form.preset]}
                        value={form.endpoint}
                        onChange={(e) => {
                          set('endpoint', e.target.value)
                        }}
                      />
                      <FieldDescription>
                        {t('createStorage.privateEndpoints')}
                      </FieldDescription>
                    </Field>
                  ) : null}
                  {provider?.needs_region ? (
                    <Field>
                      <FieldLabel htmlFor="storage-region">
                        {t('createStorage.region')}
                      </FieldLabel>
                      <Input
                        id="storage-region"
                        placeholder={
                          provider.default_region || REGION_HINT[form.preset]
                        }
                        value={form.region}
                        onChange={(e) => {
                          set('region', e.target.value)
                        }}
                      />
                    </Field>
                  ) : null}
                  {savedKey.data ? (
                    <SavedKeyPicker
                      data={savedKey.data}
                      brand={storagePresetBrand(form.preset)}
                      value={connection}
                      onChange={savedKey.setPicked}
                    />
                  ) : null}
                  {connection ? null : (
                    <div className="grid gap-3 sm:grid-cols-2">
                      <Field>
                        <FieldLabel htmlFor="storage-access-key">
                          {t('storageDestinations.fix.fields.accessKeyId')}
                        </FieldLabel>
                        <Input
                          id="storage-access-key"
                          className="font-mono"
                          autoComplete="off"
                          spellCheck={false}
                          value={form.accessKeyId}
                          onChange={(e) => {
                            set('accessKeyId', e.target.value)
                          }}
                        />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="storage-secret-key">
                          {t('storageDestinations.fix.fields.secretAccessKey')}
                        </FieldLabel>
                        <SecretInput
                          id="storage-secret-key"
                          className="font-mono"
                          autoComplete="new-password"
                          value={form.secretAccessKey}
                          onChange={(e) => {
                            set('secretAccessKey', e.target.value)
                          }}
                        />
                      </Field>
                    </div>
                  )}
                  {form.preset === 'gcs' ? (
                    <FieldDescription>
                      {t('storagePage.gcsHmacHint')}
                    </FieldDescription>
                  ) : null}
                  <div aria-live="polite" className="space-y-1 empty:hidden">
                    {checked && check.data ? (
                      <>
                        <p
                          className={
                            check.data.ok
                              ? 'text-sm font-medium text-tone-success'
                              : 'text-sm font-medium text-destructive'
                          }
                        >
                          {check.data.ok
                            ? t('createStorage.testPassed')
                            : (check.data.message ?? check.data.reason)}
                        </p>
                        <ProbeSteps steps={check.data.steps} />
                      </>
                    ) : null}
                    {checked && check.error ? (
                      <p role="alert" className="text-sm text-destructive">
                        {check.error.message}
                      </p>
                    ) : null}
                  </div>
                  {notConfigured ? (
                    <Alert variant="destructive">
                      <AlertTitle>
                        {t('createStorage.notConfiguredTitle')}
                      </AlertTitle>
                      <AlertDescription>
                        {t('createStorage.notConfiguredBody')}
                      </AlertDescription>
                    </Alert>
                  ) : create.isError ? (
                    <p role="alert" className="text-sm text-destructive">
                      {create.error.message}
                    </p>
                  ) : null}
                </>
              }
              advanced={
                <div className="space-y-3">
                  {showRegion && !provider?.needs_region ? (
                    <Field>
                      <FieldLabel htmlFor="storage-region">
                        {t('createStorage.region')}
                        <span className="text-muted-foreground">
                          {' '}
                          {t('createStorage.optional')}
                        </span>
                      </FieldLabel>
                      <Input
                        id="storage-region"
                        placeholder={
                          provider?.default_region || REGION_HINT[form.preset]
                        }
                        value={form.region}
                        onChange={(e) => {
                          set('region', e.target.value)
                        }}
                      />
                    </Field>
                  ) : null}
                  <div className="flex items-center gap-2 text-sm">
                    <Checkbox
                      id="storage-virtual-hosted"
                      checked={form.virtualHosted}
                      onCheckedChange={(v) => {
                        set('virtualHosted', v === true)
                      }}
                    />
                    <label htmlFor="storage-virtual-hosted">
                      {t('createStorage.virtualHosted')}
                    </label>
                  </div>
                  <div className="flex items-center gap-2 text-sm">
                    <Checkbox
                      id="storage-verify"
                      checked={form.verify}
                      onCheckedChange={(v) => {
                        set('verify', v === true)
                      }}
                    />
                    <label htmlFor="storage-verify">
                      {t('createStorage.testFirst')}
                    </label>
                  </div>
                </div>
              }
              footer={
                <>
                  <Button type="submit" disabled={missing || create.isPending}>
                    {create.isPending
                      ? t('createStorage.connecting')
                      : t('createStorage.connect')}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    disabled={missing || check.isPending}
                    onClick={() => {
                      check.mutate(request())
                    }}
                  >
                    {check.isPending
                      ? t('createStorage.testing')
                      : t('createStorage.test')}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => {
                      handleOpenChange(false)
                    }}
                  >
                    {t('createStorage.cancel')}
                  </Button>
                </>
              }
            />
          </form>
        </div>
      </ModalShell>
    </>
  )
}
