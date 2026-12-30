// id: 5fd764997dc4

import { CopyCommandButton } from './CopyCommandButton'
import type { CreateAppRequest } from '../queries/apps'
import { activeClient } from '../lib/cliCommand'
import { createAppCommand } from '../lib/createCommands'
import { NewAppPreflight } from './PreflightPanel'
import { lazy, Suspense, useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { WhyDisabled } from './WhyDisabled'
import i18n from 'i18next'
import { Controller } from 'react-hook-form'
import { z } from 'zod'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Field,
  FieldError,
  FieldHint,
  FieldLabel,
  FieldSectionLabel,
} from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { FormErrorSummary } from '@/components/ui/form-error-summary'
import { useAddQuickDatabase } from '../hooks/useAddQuickDatabase'
import { useQuickDatabaseDraft } from '../hooks/useQuickDatabaseDraft'
import { useCreateApp } from '../queries/apps'
import { useNodeListOptional } from '../queries/nodes'
import { useProjectListOptional } from '../queries/projects'
import { defaultCreateProject } from '../lib/createProject'
import { useFormDraft } from '../hooks/useFormDraft'
import { usePersistedFlag } from '../hooks/usePersistedFlag'
import { useAppForm } from '../hooks/useAppForm'
import { useNameFree } from '../hooks/useNameFree'
import { appNameMessage, appNameProblem } from '../lib/appName'
import { AppNameHint } from './AppNameHint'
import {
  HEALTH_CHECK_DEFAULT_PATH,
  healthCheckFrom,
} from '../lib/healthCheckDefaults'
import {
  buildCreateResourceSuccessHandler,
  resolveSubmittedNodeId,
  resolveSubmittedProjectId,
  useOpenCreatedApp,
} from '../lib/createResourcePlacement'
import { CreateFormShell } from './CreateFormShell'
import { CreateAppStorageFields } from './CreateAppStorageFields'
import {
  storagePaths,
  storageRowsSchema,
  volumesPayload,
} from '../lib/createAppVolumes'
import {
  envPayloadFrom,
  envRowsBlocked,
  type EnvHintRow,
} from '../lib/createAppFromGit'
import { CreateAppEnvFields } from './CreateAppEnvFields'
import { useSecretsOff } from '../hooks/useSecretsOff'
import { usePortFromImage } from '../hooks/usePortFromImage'
import { useCanWriteSensitive } from '../hooks/useCanWriteSensitive'
import { imageRegistryHost, type RegistryLogin } from '../lib/registryLogin'
import { CreateRegistryCredentialDialog } from './CreateRegistryCredentialDialog'
import {
  AUTO_NODE_VALUE,
  LOCAL_NODE_VALUE,
  NO_PROJECT_VALUE,
  NodeSelectField,
  ProjectSelectField,
} from './PlacementFields'
import { RegistryImagePicker } from './RegistryImagePicker'
import { normalizeImageInput } from '../lib/imageInput'
import { imageRefProblem } from '../lib/formChecks'
import { CreateHttpsOption } from './CreateHttpsOption'
import { useRequestHttps } from '../hooks/useRequestHttps'
import { optionalDomainField } from '../lib/createAppFromGit'
import { normalizeDomainInput } from '../lib/domainWizard'

const DockerHubTagPopover = lazy(() =>
  import('./newapp/DockerHubTagPopover').then((m) => ({
    default: m.DockerHubTagPopover,
  })),
)
const QuickDatabaseSection = lazy(() =>
  import('./QuickDatabaseSection').then((m) => ({
    default: m.QuickDatabaseSection,
  })),
)
import { K8sTargetError, K8sTargetFields } from './newapp/K8sTargetFields'
import { targetErrorKey, useK8sTargetState } from '../lib/k8sTarget'
import { QuotaReachedHint } from './teams/QuotaReachedHint'

// Mirrors validateAppResource (internal/api/apps.go) client-side for
// fast feedback: name and image non-empty, port a positive integer.
// This is a sanity check, not a substitute for the server's own
// validation, on submit the real request still goes out and the real
// response (including a 409 on a duplicate name) is what onSubmit
// below shows, this schema only stops the obviously-invalid case from
// making a round trip at all.
//
// port uses z.coerce.number() the same way CreateAlertRuleDialog's
// threshold/restartCountThreshold fields do, since it's bound to a raw
// <input type="number">: the field-value type register/defaultValues
// bind to (z.input, effectively unknown for a coerced field) differs
// from the post-validation submit type (z.output, a real number), so
// useForm's generic needs both spelled out below, same reasoning that
// file's own comment gives.
// Sentinel for "use the store's own default", the same reasoning
// LOCAL_NODE_VALUE documents for the node field just above: base-ui's
// Select can't use an empty string as a real item value, and leaving
// strategy unset entirely is exactly what should happen when an
// operator doesn't touch this field (validateAppResource,
// internal/api/apps.go, already treats an empty Strategy as "fall
// through to store.DefaultDeployStrategy").
const STRATEGY_DEFAULT_VALUE = '__default__'

// Suggests an app name from a picked `host/repository:tag` image
// reference, e.g. "ghcr.io/you/marketing-site:latest" -> "marketing-site".
// Mirrors CreateAppFromGitFields.tsx's repoSlugFrom: only ever used to
// prefill Name while it's still blank, never to overwrite a typed value.
function imageSlugFrom(imageRef: string): string {
  const lastSegment = imageRef.trim().split('/').filter(Boolean).pop() ?? ''
  const withoutTag = (lastSegment.split('@')[0] ?? '').replace(/:[^:]*$/, '')
  return withoutTag
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
}

const createAppSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, 'Name is required')
      .superRefine((value, ctx) => {
        const problem = appNameProblem(value)
        if (problem) {
          ctx.addIssue({ code: 'custom', message: appNameMessage(problem) })
        }
      }),
    image: z
      .string()
      .trim()
      .min(1, 'Image is required')
      .superRefine((value, ctx) => {
        const problem = imageRefProblem(value)
        if (problem) {
          ctx.addIssue({
            code: 'custom',
            message: i18n.t(`formChecks:${problem}`),
          })
        }
      }),
    port: z.coerce
      .number({ error: 'Port is required' })
      .int('Port must be a whole number')
      .positive('Port must be a positive integer')
      .max(65535, 'Port must be 65535 or lower'),
    // Optional target node id, empty string means the local node. Only
    // ever populated from the Select below, which only ever offers real
    // node ids or the local sentinel, so no further validation is needed
    // beyond what the Select already constrains it to.
    node: z.string().optional(),
    // Optional project id, same shape as node above.
    project: z.string().optional(),
    strategy: z.enum([
      'recreate',
      'blue-green',
      'rolling',
      STRATEGY_DEFAULT_VALUE,
    ]),
    // Left as a plain trimmed string rather than z.coerce.number: an empty
    // string here means "use store.DefaultReplicas", which a coerced
    // number field can't represent (Number('') is 0, a real, different
    // value), so validation into a real optional number happens in
    // onSubmit below instead, after this schema has confirmed the field is
    // either blank or a valid positive integer string.
    replicas: z
      .string()
      .trim()
      .refine(
        (v) => v === '' || (/^\d+$/.test(v) && Number(v) > 0),
        'Replicas must be a positive whole number, or left blank for the default',
      ),
    healthCheckEnabled: z.boolean(),
    healthCheckPath: z.string().trim(),
    domain: optionalDomainField,
    https: z.boolean(),
    volumes: storageRowsSchema,
  })
  .superRefine((values, ctx) => {
    if (!values.healthCheckEnabled) return
    if (!values.healthCheckPath) {
      ctx.addIssue({
        code: 'custom',
        message: 'Health check path is required',
        path: ['healthCheckPath'],
      })
    } else if (!values.healthCheckPath.startsWith('/')) {
      ctx.addIssue({
        code: 'custom',
        message: 'Path must start with /',
        path: ['healthCheckPath'],
      })
    }
  })

type CreateAppFormInput = z.input<typeof createAppSchema>
type CreateAppFormOutput = z.output<typeof createAppSchema>

const BASE_VALUES: CreateAppFormInput = {
  name: '',
  image: '',
  port: '',
  node: AUTO_NODE_VALUE,
  project: NO_PROJECT_VALUE,
  strategy: STRATEGY_DEFAULT_VALUE,
  replicas: '',
  // Off by default: a guessed path fails the first deploy of an image that
  // does not serve it. The port readiness gate still applies.
  healthCheckEnabled: false,
  healthCheckPath: '',
  domain: '',
  https: false,
  volumes: [],
}

// New apps start in the project picked in the scope picker.
function initialValues(): CreateAppFormInput {
  return { ...BASE_VALUES, project: defaultCreateProject() || NO_PROJECT_VALUE }
}

// The name/image/port(/node/health) field set and its submit logic,
// factored out of what used to be CreateAppDialog's own body so the
// exact same validation/mutation code backs both that standalone dialog
// and CreateResourceWizard's step 2 "Docker image" path: one schema, one
// useCreateApp call, not copy-pasted a second time for the wizard.
// A manually-created app via this form is the "already have a built image"
// path, distinct from and unaffected by the git-push spec path.
export function CreateAppFields({
  open,
  onCreated,
}: {
  /** The owning dialog's own open state. Used only to reset this
   *  form's local state (react-hook-form values plus the mutation's
   *  own error state) the moment the dialog closes: base-ui's Dialog
   *  keeps its popup content mounted through its own closing animation
   *  rather than unmounting immediately (see ui/dialog.tsx's
   *  data-closed:animate-out), so this component can't rely on
   *  unmount to clear stale field values between one open and the
   *  next, the same way the original CreateAppDialog's own
   *  handleOpenChange used to call reset() directly. */
  open: boolean
  /** Called once the app has been created and navigation to its detail
   *  page has been kicked off. The caller (CreateAppDialog, or the
   *  wizard's step 2) uses this purely to close its own dialog/step
   *  state; this component has no "open" concept of its own. */
  onCreated: () => void
}) {
  const formId = useId()
  // formChecks is read by the schema through i18n.t, which never loads a namespace itself.
  const { t } = useTranslation(['newApp', 'formChecks'])
  const { t: tGit } = useTranslation('gitSource')
  const requestHttps = useRequestHttps()
  const openCreatedApp = useOpenCreatedApp()
  const createApp = useCreateApp()
  const [k8sTarget, setK8sTarget] = useK8sTargetState(open)
  // Optional convenience only, see useNodeListOptional's own doc
  // comment: a failure or empty list here must never block app
  // creation, so the node field below is simply not rendered rather
  // than surfacing a loading or error state of its own.
  const nodeList = useNodeListOptional()
  const nodes = nodeList.data ?? []
  // Optional convenience only, see useProjectListOptional's own doc
  // comment: a failure or empty list here must never block app
  // creation, the project field below is simply not rendered.
  const projectList = useProjectListOptional()
  const projects = projectList.data ?? []
  // Strategy/replicas/node/project are real fields but not ones a
  // first-time deploy needs to touch, so they start collapsed. The open
  // state is remembered per browser so a power user sets it once.
  const [showAdvanced, setShowAdvanced] = usePersistedFlag('lr.fold.createApp')
  // Kept outside the form so values never reach the localStorage draft.
  const [envRows, setEnvRows] = useState<EnvHintRow[]>([])
  const secretsOff = useSecretsOff()
  const envBlocked = envRowsBlocked(envRows, secretsOff)
  const canAddLogin = useCanWriteSensitive()
  const [login, setLogin] = useState<RegistryLogin | null>(null)
  const [loginHost, setLoginHost] = useState<string | null>(null)
  // With several nodes the choice matters, so it is not hidden.
  const multiNode = nodes.length > 1
  const form = useAppForm<CreateAppFormInput, CreateAppFormOutput>(
    createAppSchema,
    { defaultValues: initialValues() },
  )
  const {
    control,
    register,
    handleSubmit,
    formState,
    reset,
    watch,
    setValue,
    getValues,
  } = form

  useEffect(() => {
    if (!open) {
      reset(initialValues())
      createApp.reset()
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setEnvRows([])
      setLogin(null)
      setLoginHost(null)
    }
    // Only reacting to the dialog's open transition, not to reset/
    // createApp identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const { restoredFromDraft, discardDraft, dismissDraftNotice, clearDraft } =
    useFormDraft({
      storageKey: 'app-create-app-draft',
      open,
      watch,
      reset,
      defaultValues: initialValues(),
    })
  const healthCheckEnabled = watch('healthCheckEnabled')
  const nameValue = watch('name') ?? ''
  const imageValue = watch('image') ?? ''
  const portWatched: unknown = watch('port')
  const portRaw =
    typeof portWatched === 'string' || typeof portWatched === 'number'
      ? String(portWatched).trim()
      : ''
  const portNum = Number(portRaw)
  const database = useQuickDatabaseDraft(nameValue, open)
  const addDatabase = useAddQuickDatabase()
  const portOutOfRange =
    portRaw !== '' &&
    (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535)
  const imagePort = usePortFromImage({
    image: imageValue,
    port: portRaw,
    setPort: (value) => {
      setValue('port', value, {
        shouldValidate: value !== '',
        shouldDirty: true,
      })
    },
  })
  const nameFree = useNameFree('app', nameValue, open)
  const nameTaken = nameFree === false
  const missing = [
    nameValue.trim() === '' ? t('fields.name') : null,
    imageValue.trim() === '' ? t('fields.image') : null,
    portRaw === '' ? t('fields.port') : null,
  ].filter((m): m is string => m !== null)

  const requestFrom = (values: CreateAppFormOutput): CreateAppRequest => {
    const image = normalizeImageInput(values.image.trim())
    const nodeId = values.node ?? LOCAL_NODE_VALUE
    return {
      name: values.name.trim(),
      image,
      port: values.port,
      domains: values.domain ? [values.domain] : undefined,
      volumes: volumesPayload(values.volumes),
      ...envPayloadFrom(envRows),
      registry_credential:
        login && login.host === imageRegistryHost(image)
          ? login.name
          : undefined,
      // Both left undefined (omitted from the request body entirely,
      // rather than sent as "" / 0) when the operator didn't touch
      // them, so the server's own default-fallthrough applies exactly
      // as it does for a service saved with no strategy/replicas at
      // all.
      strategy:
        values.strategy === STRATEGY_DEFAULT_VALUE
          ? undefined
          : values.strategy,
      replicas: values.replicas === '' ? undefined : Number(values.replicas),
      health: healthCheckFrom(
        values.healthCheckEnabled,
        values.healthCheckPath,
      ),
      project_id: resolveSubmittedProjectId(values.project),
      // Only sent once the operator has actually opened the advanced
      // panel: leaving node_id undefined (dropped from the JSON body
      // entirely) whenever they never touched it lets the server
      // auto-place this app via simple spread scheduling, see
      // CreateAppRequest's own doc comment (queries/apps.ts). Opening
      // advanced and submitting "Local node" (the field's own default)
      // still counts as an explicit choice here, sent as '', so it's
      // never silently overridden by that auto-placement.
      node_id: resolveSubmittedNodeId(showAdvanced || multiNode, nodeId),
      target:
        k8sTarget.enabled && k8sTarget.cluster !== ''
          ? {
              kind: 'kubernetes',
              cluster: k8sTarget.cluster,
              namespace: k8sTarget.namespace.trim() || 'default',
            }
          : undefined,
    }
  }

  const parsed = createAppSchema.safeParse(watch())
  const command =
    parsed.success &&
    !nameTaken &&
    !portOutOfRange &&
    !envBlocked &&
    (k8sTarget.enabled || database.problem === null)
      ? createAppCommand(activeClient(), requestFrom(parsed.data), {
          https: parsed.data.https,
          notes:
            database.draft.enabled && !k8sTarget.enabled
              ? [
                  {
                    key: 'database',
                    detail: `${database.draft.engine} ${database.name}`,
                  },
                ]
              : [],
        })
      : null

  const onSubmit = handleSubmit((values) => {
    createApp.mutate(requestFrom(values), {
      onSuccess: (created) => {
        if (values.https) requestHttps(values.domain)
        const finish = () => {
          buildCreateResourceSuccessHandler({
            resourceLabel: 'App',
            clearDraft,
            onCreated,
            onNavigate: openCreatedApp,
          })(created)
        }
        if (!database.draft.enabled || k8sTarget.enabled) {
          finish()
          return
        }
        void addDatabase
          .add(
            created,
            { engine: database.draft.engine, name: database.name },
            // An image app can be running before the link exists.
            { restart: true },
          )
          .then(finish)
      },
    })
  })

  return (
    <CreateFormShell
      id={formId}
      onSubmit={onSubmit}
      restoredFromDraft={restoredFromDraft}
      onDiscardDraft={discardDraft}
      onDismissDraftNotice={dismissDraftNotice}
    >
      <FormErrorSummary
        form={form}
        fields={{
          name: { label: t('fields.name'), id: 'app-name' },
          image: { label: t('fields.image'), id: 'app-image' },
          port: { label: t('fields.port'), id: 'app-port' },
          domain: { label: tGit('network.domain'), id: 'app-domain' },
          healthCheckPath: {
            label: t('fields.healthPath'),
            id: 'app-health-path',
          },
          replicas: { label: t('fields.replicas'), id: 'app-replicas' },
        }}
      />
      <div className="space-y-4">
        <FieldSectionLabel>{t('fields.basics')}</FieldSectionLabel>
        <Field>
          <FieldLabel htmlFor="app-name">{t('fields.name')}</FieldLabel>
          <Input
            id="app-name"
            placeholder={t('fields.namePlaceholder')}
            {...register('name')}
          />
          {appNameProblem(nameValue) ? (
            <AppNameHint
              value={nameValue}
              onUse={(name) => {
                setValue('name', name, {
                  shouldValidate: true,
                  shouldDirty: true,
                })
              }}
            />
          ) : (
            <FieldError errors={[formState.errors.name]} />
          )}
          {nameTaken && !formState.errors.name ? (
            <FieldError>
              {t('fields.nameTaken', { name: nameValue.trim() })}
            </FieldError>
          ) : null}
        </Field>

        <RegistryImagePicker
          onSelect={(imageRef) => {
            setValue('image', imageRef, {
              shouldValidate: true,
              shouldDirty: true,
            })
            imagePort.lookUp(imageRef)
            if (!getValues('name').trim()) {
              const slug = imageSlugFrom(imageRef)
              if (slug) {
                setValue('name', slug, {
                  shouldValidate: true,
                  shouldDirty: true,
                })
              }
            }
          }}
        />

        <Field>
          <FieldLabel htmlFor="app-image">{t('fields.image')}</FieldLabel>
          <Input
            id="app-image"
            placeholder={t('fields.imagePlaceholder')}
            {...register('image', {
              onBlur: () => {
                const typed = getValues('image')
                const image = normalizeImageInput(typed)
                if (image !== typed) {
                  setValue('image', image, {
                    shouldValidate: true,
                    shouldDirty: true,
                  })
                }
                imagePort.lookUp(image)
              },
            })}
          />
          <Suspense fallback={null}>
            <DockerHubTagPopover
              image={watch('image') ?? ''}
              onPick={(ref) => {
                setValue('image', ref, {
                  shouldValidate: true,
                  shouldDirty: true,
                })
                imagePort.lookUp(ref)
              }}
            />
          </Suspense>
          <FieldHint>{t('fields.imageHint')}</FieldHint>
          <FieldError errors={[formState.errors.image]} />
        </Field>
      </div>

      <div className="space-y-4">
        <FieldSectionLabel>{t('fields.networking')}</FieldSectionLabel>
        <Field>
          <FieldLabel htmlFor="app-port">{t('fields.port')}</FieldLabel>
          <Input
            id="app-port"
            type="number"
            step="1"
            min="1"
            placeholder={t('fields.portPlaceholder')}
            {...register('port', { onChange: imagePort.onPortEdit })}
          />
          <FieldHint>
            {imagePort.matches
              ? t('fields.portFromImage', { ports: imagePort.exposed })
              : t('fields.portHint')}
          </FieldHint>
          {imagePort.mismatch ? (
            <p className="text-xs text-warning" role="status">
              {t('fields.portNotExposed', {
                ports: imagePort.exposed,
                port: portRaw,
              })}
            </p>
          ) : null}
          {imagePort.mismatch ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="self-start"
              onClick={imagePort.useFirst}
            >
              {t('fields.useImagePort', { port: imagePort.first })}
            </Button>
          ) : null}
          <FieldError errors={[formState.errors.port]} />
          {portOutOfRange && !formState.errors.port ? (
            <FieldError>{t('fields.portRange')}</FieldError>
          ) : null}
        </Field>
        <Field>
          <FieldLabel htmlFor="app-domain">{tGit('network.domain')}</FieldLabel>
          <Input
            id="app-domain"
            className="font-mono"
            placeholder="app.example.com" // i18n-ignore
            autoComplete="off"
            spellCheck={false}
            {...register('domain')}
          />
          <FieldError errors={[formState.errors.domain]} />
        </Field>
        <CreateHttpsOption
          domain={normalizeDomainInput(watch('domain') ?? '')}
          checked={watch('https') ?? false}
          onCheckedChange={(v) => {
            setValue('https', v, { shouldDirty: true })
          }}
        />
      </div>

      <CreateAppEnvFields rows={envRows} onRowsChange={setEnvRows} />

      <Controller
        control={control}
        name="volumes"
        render={({ field }) => (
          <CreateAppStorageFields
            value={field.value ?? []}
            onChange={field.onChange}
          />
        )}
      />

      {k8sTarget.enabled ? null : (
        <Suspense fallback={null}>
          <QuickDatabaseSection
            draft={database.draft}
            name={database.name}
            problem={database.problem}
            disabled={addDatabase.pending}
            onChange={database.setDraft}
          />
        </Suspense>
      )}

      <div className="space-y-4">
        <FieldSectionLabel>{t('fields.healthCheck')}</FieldSectionLabel>
        <Field orientation="horizontal">
          <Controller
            control={control}
            name="healthCheckEnabled"
            render={({ field }) => (
              <Switch
                id="app-health-enabled"
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
          <FieldLabel htmlFor="app-health-enabled">
            {t('fields.healthEnable')}
          </FieldLabel>
        </Field>
        {healthCheckEnabled ? (
          <Field>
            <FieldLabel htmlFor="app-health-path">
              {t('fields.healthPath')}
            </FieldLabel>
            <Input
              id="app-health-path"
              className="font-mono"
              placeholder={HEALTH_CHECK_DEFAULT_PATH}
              {...register('healthCheckPath')}
            />
            <FieldHint>{t('fields.healthHint')}</FieldHint>
            <FieldError errors={[formState.errors.healthCheckPath]} />
          </Field>
        ) : null}
      </div>

      {multiNode ? (
        <Controller
          control={control}
          name="node"
          render={({ field }) => (
            <NodeSelectField
              idPrefix="app"
              nodes={nodes}
              withAuto
              value={field.value ?? AUTO_NODE_VALUE}
              onValueChange={field.onChange}
              error={[formState.errors.node]}
            />
          )}
        />
      ) : null}

      {nodes.length > 0 || projects.length > 0 ? (
        <button
          type="button"
          onClick={() => {
            setShowAdvanced((prev) => !prev)
          }}
          aria-expanded={showAdvanced}
          className="w-fit text-xs font-medium text-muted-foreground hover:text-foreground"
        >
          {showAdvanced ? t('fields.hideAdvanced') : t('fields.showAdvanced')}
        </button>
      ) : null}

      {showAdvanced ? (
        <div className="space-y-4 rounded-lg border border-dashed border-border p-3">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="app-strategy">
                {t('fields.strategy')}
              </FieldLabel>
              <Controller
                control={control}
                name="strategy"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger id="app-strategy" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={STRATEGY_DEFAULT_VALUE}>
                        {t('fields.strategyDefault')}
                      </SelectItem>
                      <SelectItem value="recreate">
                        {t('fields.strategyRecreate')}
                      </SelectItem>
                      <SelectItem value="blue-green">
                        {t('fields.strategyBlueGreen')}
                      </SelectItem>
                      <SelectItem value="rolling">
                        {t('fields.strategyRolling')}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
              <FieldHint>{t('fields.strategyHint')}</FieldHint>
              <FieldError errors={[formState.errors.strategy]} />
            </Field>

            <Field>
              <FieldLabel htmlFor="app-replicas">
                {t('fields.replicas')}
              </FieldLabel>
              <Input
                id="app-replicas"
                type="number"
                step="1"
                min="1"
                placeholder="1"
                {...register('replicas')}
              />
              <FieldHint>{t('fields.replicasHint')}</FieldHint>
              <FieldError errors={[formState.errors.replicas]} />
            </Field>
          </div>

          {multiNode ? null : (
            <Controller
              control={control}
              name="node"
              render={({ field }) => (
                <NodeSelectField
                  idPrefix="app"
                  nodes={nodes}
                  value={field.value ?? LOCAL_NODE_VALUE}
                  onValueChange={field.onChange}
                  error={[formState.errors.node]}
                />
              )}
            />
          )}

          <Controller
            control={control}
            name="project"
            render={({ field }) => (
              <ProjectSelectField
                idPrefix="app"
                projects={projects}
                value={field.value ?? NO_PROJECT_VALUE}
                onValueChange={field.onChange}
                error={[formState.errors.project]}
              />
            )}
          />
        </div>
      ) : null}

      <NewAppPreflight
        login={login}
        onAddLogin={canAddLogin ? setLoginHost : undefined}
        request={{
          name: watch('name')?.trim() || undefined,
          image: watch('image')?.trim() || undefined,
          port: Number(watch('port')) || undefined,
          volume_paths: storagePaths(watch('volumes')),
          env_keys: envRows.map((r) => r.name.trim()).filter(Boolean),
        }}
        onAddStorage={(path) => {
          setValue(
            'volumes',
            [...(getValues('volumes') ?? []), { name: '', path }],
            { shouldDirty: true },
          )
        }}
      />

      {loginHost ? (
        <CreateRegistryCredentialDialog
          initialHost={loginHost}
          onDismiss={() => {
            setLoginHost(null)
          }}
          onCreated={(created) => {
            setLogin({ name: created.name, host: created.registry_host })
          }}
        />
      ) : null}

      <K8sTargetFields value={k8sTarget} onChange={setK8sTarget} />

      {createApp.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {targetErrorKey(createApp.error) ? (
              <K8sTargetError suffix={targetErrorKey(createApp.error)} />
            ) : (
              createApp.error.message
            )}
            <QuotaReachedHint error={createApp.error} />
          </AlertDescription>
        </Alert>
      ) : null}

      <ModalFooter
        status={
          <WhyDisabled
            reasons={[
              !k8sTarget.enabled && database.problem !== null && 'database',
              nameTaken && 'nameTaken',
              appNameProblem(nameValue) !== null &&
                (nameValue.trim() === '' ? 'name' : 'nameInvalid'),
              portOutOfRange && 'port',
              envBlocked && 'env',
            ]}
          />
        }
      >
        <CopyCommandButton command={command} />
        <Button
          type="submit"
          form={formId}
          disabled={
            createApp.isPending ||
            addDatabase.pending ||
            (!k8sTarget.enabled && database.problem !== null) ||
            nameTaken ||
            appNameProblem(nameValue) !== null ||
            portOutOfRange ||
            envBlocked
          }
        >
          {createApp.isPending || addDatabase.pending
            ? t('fields.creating')
            : missing.length > 0
              ? t('fields.createMissing', { missing: missing.join(', ') })
              : t('fields.create')}
        </Button>
      </ModalFooter>
    </CreateFormShell>
  )
}
