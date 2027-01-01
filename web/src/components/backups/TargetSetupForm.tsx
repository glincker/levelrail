import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { SecretInput } from '@/components/ui/secret-input'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { BrandTile } from '../BrandLogoBadge'
import { R2BackupTargetDialog } from '../R2BackupTargetDialog'
import { LogoTiles } from '../onboarding/LogoTiles'
import { backupTargetFieldsQueryOptions } from '../../queries/fieldDescriptors'
import { DescriptorFields } from '../DescriptorFields'
import { backupCoverageKeys } from '../../queries/backupCoverage'
import {
  backupTargetListQueryOptions,
  useCreateBackupTarget,
  useSavedKey,
  useTestBackupTarget,
} from '../../queries/backupTargets'
import type { BackupTarget } from '../../types/backupTarget'
import { SavedKeyPicker } from './SavedKeyPicker'
import { DestinationActions } from './destination/DestinationActions'
import { DestinationTest } from './destination/DestinationTest'
import { useDestinationCheck } from './destination/useDestinationCheck'
import {
  buildTargetRequest,
  presetBrand,
  presetById,
  presetStorage,
  resolveEndpoint,
  TARGET_PRESETS,
  type PresetId,
  type TargetFormValues,
} from './targetPresets'

// The S3 style fields every preset shares, in form order.
const SUGGESTED: PresetId = 'r2'

const S3_FIELD_IDS = [
  'name',
  's3.bucket',
  's3.region',
  's3.endpoint',
  's3.access_key_id',
  's3.secret_access_key',
]

// Wire key of a descriptor to the form value it edits.
const FORM_KEY: Record<string, keyof TargetFormValues> = {
  name: 'name',
  bucket: 'bucket',
  region: 'region',
  endpoint: 'endpoint',
  access_key_id: 'accessKeyId',
  secret_access_key: 'secretAccessKey',
}
function descriptorValues(v: TargetFormValues): Record<string, string> {
  return {
    name: v.name,
    bucket: v.bucket,
    region: v.region,
    endpoint: v.endpoint,
    access_key_id: v.accessKeyId,
    secret_access_key: v.secretAccessKey,
  }
}

const EMPTY: TargetFormValues = {
  name: '',
  bucket: '',
  region: '',
  endpoint: '',
  accessKeyId: '',
  secretAccessKey: '',
}

const KEY_FIELD_IDS = ['s3.access_key_id', 's3.secret_access_key']

export type TargetPart = 'provider' | 'place' | 'keys'

/** TargetSetupForm connects an S3-compatible destination from a provider preset. */
export function TargetSetupForm({
  onCreated,
  offServerOnly = false,
  guided,
}: {
  onCreated: (target: BackupTarget) => void
  offServerOnly?: boolean
  /** Shows one part of the form at a time; the caller holds which one. */
  guided?: {
    part: TargetPart
    nextLabel: string
    onPart: (part: TargetPart) => void
  }
}) {
  const { data: existing } = useQuery(backupTargetListQueryOptions())
  const localRoot = existing?.find((x) => x.local_root)?.local_root
  const { t } = useTranslation('backups')
  const { t: tKey } = useTranslation()
  const fields = useQuery({
    ...backupTargetFieldsQueryOptions(),
    retry: false,
  })
  const registry = fields.data
  const descriptors = (registry?.fields ?? [])
    .filter((f) => S3_FIELD_IDS.includes(f.id))
    // Visibility is decided here by preset, the registry rule keys on the dialog's provider.
    .map((f) => ({ ...f, show_when: undefined }))
  const create = useCreateBackupTarget()
  const queryClient = useQueryClient()
  const [presetId, setPresetId] = useState<PresetId>(SUGGESTED)
  const [values, setValues] = useState<TargetFormValues>(EMPTY)
  const [missing, setMissing] = useState<keyof TargetFormValues | null>(null)
  const preset = presetById(presetId)
  const {
    data: savedKeys,
    useConnection,
    setPicked,
  } = useSavedKey(presetStorage(presetId))

  // A test needs no name, so a placeholder stands in until one is typed.
  const draft = buildTargetRequest(
    preset,
    { ...values, name: values.name || 'check' },
    useConnection,
  )
  const draftRequest = 'request' in draft ? draft.request : null
  const check = useDestinationCheck(draftRequest)
  const testTarget = useTestBackupTarget()

  function runTest() {
    if ('missing' in draft) setMissing(draft.missing)
    else check.run()
  }

  function set<K extends keyof TargetFormValues>(key: K, v: string) {
    setValues((prev) => ({ ...prev, [key]: v }))
    if (missing === key) setMissing(null)
  }

  function pick(id: PresetId) {
    setPresetId(id)
    setPicked(null)
    setMissing(null)
    setValues((prev) => ({
      ...prev,
      // Only a name that was typed survives a change of provider.
      name:
        guided &&
        (!prev.name || prev.name === t(`target.preset.${presetId}.name`))
          ? t(`target.preset.${id}.name`)
          : prev.name,
      region: '',
      endpoint: '',
    }))
    guided?.onPart('place')
  }

  async function adoptR2Target(id: string) {
    const list = await queryClient.fetchQuery({
      ...backupTargetListQueryOptions(),
      staleTime: 0,
    })
    void queryClient.invalidateQueries({ queryKey: backupCoverageKeys.all })
    const target = list.find((x) => x.id === id)
    if (target) onCreated(target)
  }

  function submit(event: React.FormEvent) {
    event.preventDefault()
    const built = buildTargetRequest(preset, values, useConnection)
    if (guided?.part === 'place') {
      const gap = 'missing' in built ? built.missing : null
      if (gap && gap !== 'accessKeyId' && gap !== 'secretAccessKey')
        setMissing(gap)
      else guided.onPart('keys')
      return
    }
    if ('missing' in built) {
      setMissing(built.missing)
      return
    }
    // Enter on an untested form tests it instead of saving.
    if (!check.passed) {
      check.run()
      return
    }
    save()
  }

  function save() {
    const built = buildTargetRequest(preset, values, useConnection)
    if ('missing' in built) {
      setMissing(built.missing)
      return
    }
    const untested = !check.passed
    create.mutate(built.request, {
      onSuccess: (target) => {
        void queryClient.invalidateQueries({
          queryKey: backupCoverageKeys.all,
        })
        // Saving anyway records the failure on the destination, so it shows as not working.
        if (untested) testTarget.mutate(target.id)
        toast.add({
          title: untested
            ? t('destinationTest.savedBroken', { name: target.name })
            : t('target.connected', { name: target.name }),
          type: untested ? 'error' : 'success',
        })
        onCreated(target)
      },
    })
  }

  const part = guided?.part
  const presets = TARGET_PRESETS.filter(
    (p) => !offServerOnly || p.id !== 'local',
  )
  const showPlace = !part || part === 'place'
  const showKeys = !part || part === 'keys'

  const endpointPlaceholder =
    resolveEndpoint(preset, '', values.region) || preset.endpoint

  return (
    <form
      className="@container space-y-4"
      onSubmit={submit}
      aria-label={t('target.formLabel')}
    >
      {part === 'provider' ? (
        <LogoTiles
          label={t('target.providerLabel')}
          onPick={(id) => {
            const next = presets.find((p) => p.id === id)
            if (next) pick(next.id)
          }}
          tiles={presets.map((p) => {
            const name = t(`target.preset.${p.id}.name`)
            return {
              id: p.id,
              name,
              suggested: p.id === SUGGESTED,
              mark: (
                <BrandTile name={presetBrand(p.id)} label={name}>
                  {p.id === 'local' ? (
                    <ServerGlassIcon aria-hidden="true" className="size-6" />
                  ) : undefined}
                </BrandTile>
              ),
            }
          })}
        />
      ) : null}
      {!part ? (
        <div
          role="radiogroup"
          aria-label={t('target.providerLabel')}
          className="grid grid-cols-2 gap-2 sm:grid-cols-3 @xl:grid-cols-4"
        >
          {presets.map((p) => (
            <button
              key={p.id}
              type="button"
              role="radio"
              aria-checked={p.id === presetId}
              onClick={() => pick(p.id)}
              className={cn(
                'flex flex-col items-start gap-2 rounded-lg border px-3 py-3 text-left sm:flex-row sm:items-center sm:gap-3 @xl:px-2 @xl:gap-2 text-sm transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
                p.id === presetId
                  ? 'border-state-accent bg-state-selected'
                  : 'border-border hover:bg-muted',
              )}
            >
              <BrandTile
                name={presetBrand(p.id)}
                label={t(`target.preset.${p.id}.name`)}
              >
                {p.id === 'local' ? (
                  <ServerGlassIcon aria-hidden="true" className="size-6" />
                ) : undefined}
              </BrandTile>
              <span className="min-w-0">
                <span className="block font-medium wrap-anywhere">
                  {t(`target.preset.${p.id}.name`)}
                </span>
                <span
                  className={cn(
                    'block text-xs text-muted-foreground',
                    p.id !== presetId && '@xl:sr-only',
                  )}
                >
                  {t(`target.preset.${p.id}.hint`)}
                </span>
              </span>
            </button>
          ))}
        </div>
      ) : null}

      {presetId === 'r2' && showPlace ? (
        <R2BackupTargetDialog
          onCreated={(id) => {
            void adoptR2Target(id)
          }}
        />
      ) : null}

      {preset.sameMachine && showPlace ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon
            className="text-tone-warning"
            size="1.7em"
            aria-hidden="true"
          />
          <AlertDescription>{t('target.localWarning')}</AlertDescription>
        </Alert>
      ) : null}

      {savedKeys && showKeys ? (
        <SavedKeyPicker
          data={savedKeys}
          brand={presetBrand(presetId)}
          value={useConnection}
          onChange={(ref) => {
            setPicked(ref)
            setMissing(null)
          }}
        />
      ) : null}

      {part === 'provider' ? null : descriptors.length === 0 ? (
        fields.isError ? (
          <LoadError
            error={fields.error}
            onRetry={() => void fields.refetch()}
          />
        ) : (
          <Alert variant="destructive">
            <AlertDescription>{t('target.fieldsUnavailable')}</AlertDescription>
          </Alert>
        )
      ) : (
        <div
          className={cn(
            'grid gap-3 sm:grid-cols-2',
            part ? 'gap-4' : '@xl:grid-cols-3',
          )}
        >
          <DescriptorFields
            fields={descriptors}
            errors={check.fieldErrors}
            values={descriptorValues(values)}
            idPrefix="target"
            onChange={(key, v) => {
              const formKey = FORM_KEY[key]
              if (formKey) set(formKey, v)
            }}
            placeholder={(f) => {
              if (f.id === 'name') return t('target.placeholder.name')
              if (f.id === 's3.region') return preset.region
              if (f.id === 's3.endpoint') return endpointPlaceholder
              return undefined
            }}
            renderField={(f) => {
              if (f.id === 's3.endpoint' && preset.provider === 'aws')
                return null
              if (!(KEY_FIELD_IDS.includes(f.id) ? showKeys : showPlace))
                return null
              if (useConnection && KEY_FIELD_IDS.includes(f.id)) return null
              if (f.id !== 's3.secret_access_key') return undefined
              return (
                <Field key={f.id}>
                  <FieldLabel htmlFor="target-secret">
                    {(tKey as (key: string) => string)(f.label_key)}
                  </FieldLabel>
                  <SecretInput
                    id="target-secret"
                    value={values.secretAccessKey}
                    autoComplete="new-password"
                    onChange={(e) => {
                      set('secretAccessKey', e.target.value)
                    }}
                  />
                  <FieldError>{check.fieldErrors.secret_access_key}</FieldError>
                </Field>
              )
            }}
            fieldExtra={(f) =>
              f.id === 's3.bucket' && preset.sameMachine && localRoot ? (
                <p className="text-xs text-muted-foreground">
                  {t('target.localRootHint', { root: localRoot })}
                </p>
              ) : null
            }
          />
        </div>
      )}

      {missing ? (
        <p role="alert" className="text-sm text-destructive">
          {t('target.missing', { field: t(`target.field.${missing}`) })}
        </p>
      ) : null}
      {create.isError && showKeys ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}

      {showKeys ? <DestinationTest check={check} /> : null}

      {part === 'provider' ? null : part === 'place' ? (
        <Button type="submit">{guided?.nextLabel}</Button>
      ) : (
        <DestinationActions
          check={check}
          ready={draftRequest !== null}
          onTest={runTest}
          saving={create.isPending}
          saveLabel={t('target.connect')}
          savingLabel={t('target.connecting')}
          onSaveAnyway={save}
        />
      )}
    </form>
  )
}
