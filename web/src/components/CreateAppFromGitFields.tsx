// build: b34c59f110b7

import { CopyCommandButton } from './CopyCommandButton'
import type { CreateAppRequest } from '../queries/apps'
import { activeClient } from '../lib/cliCommand'
import { createAppCommand, createGitAppCommand } from '../lib/createCommands'
import { lazy, Suspense, useEffect, useRef, useState, useId } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { WhyDisabled } from './WhyDisabled'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Field,
  FieldError,
  FieldLabel,
  FieldSectionLabel,
} from '@/components/ui/field'
import { toast, toastAction } from '@/components/ui/toast'
import { useAddQuickDatabase } from '../hooks/useAddQuickDatabase'
import { useQuickDatabaseDraft } from '../hooks/useQuickDatabaseDraft'
import { useCreateApp } from '../queries/apps'
import { triggerBuild, type TriggerBuildInput } from '../queries/builds'
import { deployKeys } from '../queries/deploys'
import { deployAttemptKeys } from '../queries/deployAttempts'
import { gitSourceKeys } from '../queries/gitSources'
import {
  DEFAULT_VALUES,
  buildInputFrom,
  connectGitSourceFor,
  createAppFromGitSchema,
  envPayloadFrom,
  envRowsBlocked,
  repoSlugFrom,
  type EnvHintRow,
  type FormInput,
  type FormOutput,
} from '../lib/createAppFromGit'
import { appNameProblem } from '../lib/appName'
import { defaultCreateProject } from '../lib/createProject'
import { resolveSubmittedProjectId } from '../lib/createResourcePlacement'
import { AppNameHint } from './AppNameHint'
import { useFormDraft } from '../hooks/useFormDraft'
import { useNameFree } from '../hooks/useNameFree'
import { useDetectedPort } from '../hooks/useAutoDetectFramework'
import { healthCheckFrom } from '../lib/healthCheckDefaults'
import { DraftRestoredNotice } from './DraftRestoredNotice'
import type { FrameworkPreset } from '../queries/frameworks'
import { FrameworkPresetPicker } from './FrameworkPresetPicker'
import { GitBuildSourceFields } from './GitBuildSourceFields'
import { GitDeployStatusAlerts } from './GitDeployStatusAlerts'
import {
  GitRepoSourcePicker,
  type GitRepoSourceValue,
} from './GitRepoSourcePicker'
import { CreateAppFromGitNetworkFields } from './CreateAppFromGitNetworkFields'
import { CreateHttpsOption } from './CreateHttpsOption'
import { CreateAppStorageFields } from './CreateAppStorageFields'
import { storagePaths, volumesPayload } from '../lib/createAppVolumes'
import { normalizeDomainInput } from '../lib/domainWizard'
import { NewAppPreflight } from './PreflightPanel'
import type { PreflightRequest } from '../types/preflight'
import { useRequestHttps } from '../hooks/useRequestHttps'
import { GitSourceWebhookBanner } from './GitSourceWebhookBanner'
import { GitRepoEnvFields } from './GitRepoEnvFields'
import { useSecretsOff } from '../hooks/useSecretsOff'
import { K8sTargetError, K8sTargetFields } from './newapp/K8sTargetFields'
import { targetErrorKey, useK8sTargetState } from '../lib/k8sTarget'
import { serverUrl, useServerBase } from '../lib/serverAddress'

const QuickDatabaseSection = lazy(() =>
  import('./QuickDatabaseSection').then((m) => ({
    default: m.QuickDatabaseSection,
  })),
)

// Placeholder image tag POST /api/v1/apps is sent on step 1 of this
// form's two-request sequence (create the app record, then trigger a
// build). See CreateAppFromGitFields's own doc comment for the full
// "why a placeholder" reasoning; exported so it stays discoverable
// (e.g. from a future test) rather than a silent magic string.
export const PENDING_BUILD_TAG = 'pending-build'

// The "Dockerfile from git" step 2 path CreateResourceWizard adds: no
// existing dialog covers this (CreateAppDialog is the "already have a
// built image" path, DeployTriggerForm's own BuildFromSourceForm only
// ever runs against an app that already exists). Two backend calls,
// run in sequence:
//
//   1. POST /api/v1/apps (handleCreateApp) to create the app record.
//      validateAppResource requires a non-empty image and a positive
//      port, but there is no built image yet at this point in the
//      flow, only a git source, so this step sends `${name}:pending-build`
//      as a legible, obviously-not-final placeholder rather than
//      leaving the field looking like a real, working image tag if the
//      next step never completes.
//   2. POST /api/v1/apps/{name}/builds (handleTriggerBuild), which
//      triggers the build and returns immediately (the build itself runs
//      asynchronously on the server, see queries/builds.ts's own doc
//      comment). Once it finishes, it overwrites the app's desired image
//      via internal/deploy.Pipeline.deployDockerfile's own
//      store.SaveDesiredService call (internal/deploy/deploy.go): the
//      placeholder from step 1 stays visible until then, or is left in
//      place if the build fails.
//
// No prior precedent for this exact two-step sequencing exists anywhere
// in the codebase (grepped internal/api, internal/deploy,
// internal/webhook: every existing build/deploy path always operates on
// an app that was already created some other way). This is a
// deliberate, new design for this task, not a rediscovery of an
// existing pattern.
//
// A brief window exists between step 1 and step 2 where the reconciler
// could observe the placeholder image as this app's desired state and
// attempt (and fail) to pull it before the build finishes and
// overwrites it. This is accepted rather than engineered around:
// reconcilers in this codebase are level-triggered and idempotent by
// design, so a transient failed-pull condition during
// that window self-heals on the next reconcile once the real image
// lands, the same way any other transient desired/observed mismatch
// already does.
//
// The build mutation here is a local useMutation over queries/builds.ts's
// exported triggerBuild() fetcher, not that module's own useTriggerBuild
// hook: useTriggerBuild binds the target app name at hook-creation time
// (useTriggerBuild(appName)), but this form doesn't know the app's name
// until createApp's own onSuccess fires with the server's response, one
// render after the state that name would live in updates. Calling
// triggerBuild.mutate synchronously inside createApp's onSuccess would
// still be closed over the previous render's hook instance, bound to
// the stale (pre-creation) name. Parameterizing name per mutate() call
// instead sidesteps that entirely; the onSuccess cache-writing logic
// below is copied from useTriggerBuild verbatim so behavior stays
// identical either way.
//
// Node placement (the optional Node select CreateAppFields/
// CreateDatabaseFields both offer) is deliberately not included here:
// the task's own "minimal config" framing plus the fact that
// DeployTriggerForm's own BuildFromSourceForm, this form's closest
// sibling, has no node field either, since it always operates on an
// app whose placement was already decided. Can be added later as a
// fast-follow if wanted.
export function CreateAppFromGitFields({
  open,
  onCreated,
}: {
  /** The owning dialog's own open state, used only to reset this
   *  form's local state on close. See CreateAppFields's identical prop
   *  for the full reasoning. */
  open: boolean
  /** Called once the build has been triggered (not once it has
   *  finished, see queries/builds.ts's own doc comment) and navigation
   *  to the app's detail page has been kicked off. Not called if
   *  triggering the build itself fails: the app record already exists
   *  by then (step 1 succeeded), so the dialog stays open and the same
   *  submit button retries rather than dead-ending. */
  onCreated: () => void
}) {
  const { t: tp } = useTranslation('panelCopy')
  const { base } = useServerBase()
  const formId = useId()
  const navigate = useNavigate()
  const { t } = useTranslation('gitSource')
  const { t: tNew } = useTranslation('newApp')
  const queryClient = useQueryClient()
  const createApp = useCreateApp()
  // Whether step 1 (POST /api/v1/apps) has already succeeded for this
  // open session, so a resubmission after a build failure retries only
  // the build: the name now exists, a second createApp call would
  // 409 on it. Derived from the mutation's own last response rather
  // than tracked in separate state: createApp.reset() (called on close
  // below) already clears .data back to undefined, so there's nothing
  // extra to keep in sync by hand.
  const createdName = createApp.data?.name ?? null
  // The last repo/branch/provider picked from GitRepoSourcePicker, kept
  // separate from the zod-validated form fields (repoUrl/ref) since it
  // carries provider metadata (which connect endpoint to call) that has
  // no wire representation of its own. See connectGitSourceFor's own doc
  // comment for how a stale value here (the form fields hand-edited after
  // a pick) gets detected and ignored.
  const [source, setSource] = useState<GitRepoSourceValue | null>(null)
  const [k8sTarget, setK8sTarget] = useK8sTargetState(open)
  const [wantsHttps, setWantsHttps] = useState(false)
  const requestHttps = useRequestHttps()
  // Required env names the repo documents, filled in before the first deploy.
  const [envRows, setEnvRows] = useState<EnvHintRow[]>([])
  const secretsOff = useSecretsOff()
  // The latest POST /api/v1/build/detect result for whatever repo/ref is
  // currently in the form (see GitBuildSourceFields' own onDetected doc
  // comment), sent along with the build trigger purely to be stored on
  // the resulting deploy attempt. undefined whenever nothing was
  // detected, detection hasn't run yet, or buildType is "image".
  const [detectedFramework, setDetectedFramework] = useState<
    string | undefined
  >(undefined)
  const [detectedFrameworkId, setDetectedFrameworkId] = useState<
    string | undefined
  >(undefined)
  // See this component's own doc comment for why this wraps
  // queries/builds.ts's triggerBuild() directly instead of using that
  // module's useTriggerBuild(appName) hook.
  const buildMutation = useMutation({
    meta: { errorToast: false },
    mutationFn: ({ name, input }: { name: string; input: TriggerBuildInput }) =>
      triggerBuild(name, input),
    onSuccess: (_result, variables) => {
      // The build hasn't finished yet at this point (see
      // queries/builds.ts's own doc comment), so there is no updated app
      // or static site to write into the cache: invalidate instead, the
      // same split useTriggerBuild's own onSuccess makes.
      void queryClient.invalidateQueries({
        queryKey: deployKeys.status(variables.name),
      })
      void queryClient.invalidateQueries({
        queryKey: deployAttemptKeys.list(variables.name),
      })
    },
  })
  // Connects the git source between app creation and the first build, for
  // every provider (see connectGitSourceFor's own doc comment for the two
  // bugs this fixes). Not gated on `enabled`/`retry`: proceedAfterCreate
  // below only calls mutate() when there's actually a repo to connect, and
  // skips calling it again once it has already succeeded once this
  // session (isSuccess), so a build-only retry never re-registers a
  // second webhook on GitLab/Bitbucket.
  const connectSourceMutation = useMutation({
    meta: { errorToast: false },
    mutationFn: ({ name, values }: { name: string; values: FormOutput }) =>
      connectGitSourceFor(name, values, source),
    onSuccess: (result, variables) => {
      queryClient.setQueryData(
        gitSourceKeys.detail(variables.name),
        result.resource,
      )
    },
  })
  const {
    register,
    handleSubmit,
    formState,
    reset,
    control,
    watch,
    getValues,
    setValue,
  } = useForm<FormInput, unknown, FormOutput>({
    resolver: zodResolver(createAppFromGitSchema),
    defaultValues: DEFAULT_VALUES,
  })

  const { detectedPort, applyDetected, releasePort } = useDetectedPort({
    getPort: () => getValues('port'),
    setPort: (value) => {
      setValue('port', value, { shouldValidate: value !== '' })
    },
  })

  useEffect(() => {
    if (!open) {
      releasePort()
      reset(DEFAULT_VALUES)
      createApp.reset()
      connectSourceMutation.reset()
      buildMutation.reset()
      setSource(null)
      setWantsHttps(false)
      setEnvRows([])
      setDetectedFramework(undefined)
    }
    // Only reacting to the dialog's open transition, not to reset/
    // createApp/connectSourceMutation/buildMutation identity churn on
    // every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  // No secret field lives in this form's own values: the manual "deploy
  // token" GitRepoSourcePicker collects for a private repo stays in that
  // component's own local state (see `source` above), never flows into
  // this form's RHF values, so nothing needs excluding from the draft.
  const { restoredFromDraft, discardDraft, dismissDraftNotice, clearDraft } =
    useFormDraft({
      storageKey: 'app-create-app-git-draft',
      open,
      watch,
      reset,
      defaultValues: DEFAULT_VALUES,
      // A detected port is re-read from the repo, never restored as typed.
      excludeKeys: detectedPort ? ['port'] : [],
    })
  const healthCheckEnabled = watch('healthCheckEnabled')
  const applyFrameworkPreset = (preset: FrameworkPreset) => {
    const opts = { shouldValidate: true, shouldDirty: true }
    if (preset.build_type !== 'dockerfile') {
      setValue('buildType', preset.build_type, opts)
    }
    // Port and health go out only on create, so a retry must not change them.
    if (createdName) return
    if (preset.port > 0) {
      releasePort()
      setValue('port', String(preset.port), opts)
    }
    setValue('healthCheckEnabled', preset.health_path !== '', opts)
    setValue('healthCheckPath', preset.health_path, opts)
  }

  const database = useQuickDatabaseDraft(watch('name') ?? '', open)
  const addDatabase = useAddQuickDatabase()

  function warnNotConnected(name: string, reason: string) {
    const openSource = () => {
      void navigate({ to: '/apps/$name/source', params: { name } })
    }
    toast.add({
      title: t('connectFailed.title', { name }),
      description: t('connectFailed.description', { reason }),
      type: 'warning',
      timeout: 0,
      actionProps: toastAction(t('connectFailed.action'), openSource),
    })
    openSource()
  }

  function runBuild(name: string, values: FormOutput, connectError?: string) {
    buildMutation.mutate(
      { name, input: buildInputFrom(values, detectedFramework) },
      {
        onSuccess: (result) => {
          clearDraft()
          onCreated()
          if (connectError !== undefined) {
            warnNotConnected(name, connectError)
            return
          }
          toast.add({
            title: tp('more.git.created', { name }),
            description: tp('more.git.watching'),
            type: 'success',
          })
          // result.id is the deploy attempt id (queries/builds.ts's own
          // doc comment: empty only if attempt recording itself failed,
          // which never blocks the build). Land on its live log view
          // instead of the plain app page, the same "watch it happen"
          // landing DeployAttemptsList's own Logs link gives an
          // already-existing app's rebuild.
          if (result.id) {
            void navigate({
              to: '/apps/$name/deploys/$deployId/logs',
              params: { name, deployId: result.id },
            })
          } else {
            void navigate({ to: '/apps/$name', params: { name } })
          }
        },
      },
    )
  }

  // proceedAfterCreate runs the second and third of the three steps every
  // provider now gets (connectGitSourceFor's own doc comment): connect
  // the git source, then trigger the build. A failed connect does not
  // block the build; the user lands on the source page with the reason.
  function proceedAfterCreate(name: string, values: FormOutput) {
    const needsSource =
      values.buildType !== 'image' &&
      values.repoUrl.trim() !== '' &&
      values.ref.trim() !== ''
    if (needsSource && !connectSourceMutation.isSuccess) {
      connectSourceMutation.mutate(
        { name, values },
        {
          onSettled: (_result, error) => {
            runBuild(name, values, error?.message)
          },
        },
      )
      return
    }
    runBuild(name, values)
  }

  // Repo-documented rows do not apply to a plain image.
  function rowsFor(buildType: string): EnvHintRow[] {
    return buildType === 'image' ? envRows.filter((r) => r.custom) : envRows
  }

  const requestFrom = (values: FormOutput): CreateAppRequest => {
    return {
      name: values.name.trim(),
      image: `${values.name.trim()}:${PENDING_BUILD_TAG}`,
      port: values.port,
      domains: values.domain.trim() ? [values.domain.trim()] : undefined,
      volumes: volumesPayload(values.volumes),
      health: healthCheckFrom(
        values.healthCheckEnabled,
        values.healthCheckPath,
      ),
      ...envPayloadFrom(rowsFor(values.buildType)),
      // Outside the current project the app is filtered out of the list.
      project_id: resolveSubmittedProjectId(defaultCreateProject()),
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

  // What create would send, read from the form without rewriting it.
  const preflightRequest = (): PreflightRequest => {
    const buildType = watch('buildType')
    const domain = normalizeDomainInput(watch('domain'))
    const fromGit = buildType !== 'image'
    return {
      name: watch('name')?.trim() || undefined,
      image: fromGit ? undefined : watch('image').trim() || undefined,
      port: Number(watch('port')) || undefined,
      domains: domain ? [domain] : undefined,
      volume_paths: storagePaths(watch('volumes')),
      env_keys: rowsFor(buildType)
        .map((r) => r.name.trim())
        .filter(Boolean),
      git_url: fromGit ? watch('repoUrl').trim() || undefined : undefined,
      git_branch: fromGit ? watch('ref').trim() || undefined : undefined,
      project_id: resolveSubmittedProjectId(defaultCreateProject()),
    }
  }

  const onSubmit = handleSubmit((values) => {
    if (createdName) {
      // Retry after a previous build failure: the app record already
      // exists, so this resubmission only retries the build (and, if it
      // didn't already succeed, the git source connect), using whatever
      // values are currently in the form (e.g. a corrected ref).
      proceedAfterCreate(createdName, values)
      return
    }
    createApp.mutate(requestFrom(values), {
      onSuccess: (created) => {
        if (wantsHttps) requestHttps(values.domain)
        if (!database.draft.enabled || k8sTarget.enabled) {
          proceedAfterCreate(created.name, values)
          return
        }
        // Linked before the first build, so it starts with the variable.
        void addDatabase
          .add(created, {
            engine: database.draft.engine,
            name: database.name,
          })
          .then(() => {
            proceedAfterCreate(created.name, values)
          })
      },
    })
  })

  const envBlocked =
    !createdName && envRowsBlocked(rowsFor(watch('buildType')), secretsOff)
  const busy =
    createApp.isPending ||
    addDatabase.pending ||
    connectSourceMutation.isPending ||
    buildMutation.isPending
  // Locks name/port/domain forever once the app record exists: none of
  // the three are resent on a retry (see buildInputFrom and onSubmit
  // above), so editing them after step 1 succeeded would silently have
  // no effect. Domain already tells the user it can be changed later
  // from the app's Domains tab.
  const locked = createdName !== null
  const nameValue = watch('name') ?? ''
  // Once this form created the app, its own name reads as taken.
  const nameTaken = useNameFree('app', nameValue, open && !locked) === false
  const autoNameRef = useRef('')
  // The git/build fields ARE resent on every retry, so a failed build
  // trigger must not leave them stuck disabled: that's the only way a
  // user can act on the "fix the fields above and submit again" error
  // below. Re-lock them while a request is actually in flight.
  const buildFieldsLocked = busy || (locked && !buildMutation.isError)

  const parsed = createAppFromGitSchema.safeParse(watch())
  const commandValid =
    parsed.success &&
    !locked &&
    !nameTaken &&
    !envBlocked &&
    (k8sTarget.enabled || database.problem === null)
  const command = commandValid
    ? parsed.data.buildType === 'image'
      ? createAppCommand(
          activeClient(),
          {
            ...requestFrom(parsed.data),
            image: parsed.data.image.trim(),
          },
          { https: wantsHttps },
        )
      : createGitAppCommand(
          activeClient(),
          requestFrom(parsed.data),
          buildInputFrom(parsed.data, detectedFramework),
          {
            https: wantsHttps,
            notes: [
              { key: 'repoConnection' },
              ...(database.draft.enabled && !k8sTarget.enabled
                ? [
                    {
                      key: 'database',
                      detail: `${database.draft.engine} ${database.name}`,
                    },
                  ]
                : []),
            ],
          },
        )
    : null

  return (
    <form
      id={formId}
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="space-y-4"
    >
      {restoredFromDraft ? (
        <DraftRestoredNotice
          onDiscard={discardDraft}
          onDismiss={dismissDraftNotice}
        />
      ) : null}

      <div className="space-y-4">
        <FieldSectionLabel>{tp('more.git.source')}</FieldSectionLabel>
        {watch('buildType') !== 'image' ? (
          <GitRepoSourcePicker
            disabled={buildFieldsLocked}
            onSelect={(value) => {
              setSource(value)
              setValue('repoUrl', value.repoUrl, { shouldValidate: true })
              setValue('ref', value.branch, { shouldValidate: true })
              const current = getValues('name').trim()
              const slug = repoSlugFrom(value.repoUrl)
              if (slug && (!current || current === autoNameRef.current)) {
                setValue('name', slug, { shouldValidate: true })
                autoNameRef.current = slug
              }
            }}
          />
        ) : null}

        <Field>
          <FieldLabel htmlFor="git-app-name">{tp('more.git.name')}</FieldLabel>
          <Input
            id="git-app-name"
            placeholder={tp('more.git.namePlaceholder')}
            disabled={locked}
            {...register('name')}
          />
          {!locked && appNameProblem(watch('name')) ? (
            <AppNameHint
              value={watch('name')}
              onUse={(name) => {
                setValue('name', name, { shouldValidate: true })
              }}
            />
          ) : (
            <FieldError errors={[formState.errors.name]} />
          )}
          {!locked && nameTaken && !formState.errors.name ? (
            <FieldError>
              {tNew('fields.nameTaken', { name: nameValue.trim() })}
            </FieldError>
          ) : null}
        </Field>
      </div>

      <div className="space-y-4">
        <FieldSectionLabel>{tp('more.git.build')}</FieldSectionLabel>
        <GitBuildSourceFields
          control={control}
          register={register}
          formState={formState}
          getValues={getValues}
          setValue={setValue}
          watch={watch}
          disabled={buildFieldsLocked}
          pickedFromPicker={source !== null}
          onDetected={(result) => {
            // The port is only sent on create, so it is frozen afterwards.
            if (!createdName) applyDetected(result)
            setDetectedFramework(
              result?.detected ? result.frameworkName : undefined,
            )
            setDetectedFrameworkId(
              result?.detected ? result.frameworkId : undefined,
            )
          }}
        />
        <FrameworkPresetPicker
          detectedId={detectedFrameworkId}
          port={
            typeof watch('port') === 'string' ||
            typeof watch('port') === 'number'
              ? String(watch('port'))
              : ''
          }
          healthPath={watch('healthCheckPath')}
          portFromRepo={detectedPort !== null}
          disabled={buildFieldsLocked}
          onApply={applyFrameworkPreset}
        />
      </div>

      {/* Env rides the create call, so it locks with the record. */}
      <GitRepoEnvFields
        repoUrl={watch('buildType') === 'image' ? '' : watch('repoUrl').trim()}
        gitRef={watch('ref').trim()}
        baseDirectory={watch('baseDirectory').trim()}
        token={source?.token}
        rows={rowsFor(watch('buildType'))}
        onRowsChange={(next) => {
          // Editing in image mode must not drop the hidden repo rows.
          setEnvRows(
            watch('buildType') === 'image'
              ? [...envRows.filter((r) => !r.custom), ...next]
              : next,
          )
        }}
        disabled={busy || locked}
      />

      <CreateAppFromGitNetworkFields
        register={register}
        formState={formState}
        setValue={setValue}
        domain={watch('domain')}
        healthCheckEnabled={healthCheckEnabled}
        locked={locked}
        portSource={detectedPort ? (detectedPort.source ?? '') : null}
        onPortEdit={releasePort}
        httpsOption={
          <CreateHttpsOption
            domain={watch('domain')}
            checked={wantsHttps}
            onCheckedChange={setWantsHttps}
            disabled={locked}
          />
        }
      />

      {/* Volumes ride the create call, so they lock with the record. */}
      <Controller
        control={control}
        name="volumes"
        render={({ field }) => (
          <CreateAppStorageFields
            value={field.value ?? []}
            onChange={field.onChange}
            disabled={locked}
          />
        )}
      />

      {locked || k8sTarget.enabled ? null : (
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

      {/* The target is immutable once the app record exists. */}
      {locked ? null : (
        <K8sTargetFields value={k8sTarget} onChange={setK8sTarget} />
      )}
      {createApp.isError ? (
        <K8sTargetError suffix={targetErrorKey(createApp.error)} />
      ) : null}

      <GitDeployStatusAlerts
        connectingSource={connectSourceMutation.isPending}
        triggeringBuild={buildMutation.isPending}
        createAppError={
          createApp.isError && !targetErrorKey(createApp.error)
            ? createApp.error.message
            : undefined
        }
        connectSourceError={
          connectSourceMutation.isError
            ? connectSourceMutation.error.message
            : undefined
        }
        buildError={
          buildMutation.isError ? buildMutation.error.message : undefined
        }
      />

      {connectSourceMutation.data &&
      !connectSourceMutation.data.autoRegistered &&
      connectSourceMutation.data.resource.webhook_secret ? (
        <GitSourceWebhookBanner
          repoUrl={connectSourceMutation.data.resource.repo_url}
          webhookUrl={serverUrl(
            base,
            connectSourceMutation.data.resource.webhook_url,
          )}
          webhookSecret={connectSourceMutation.data.resource.webhook_secret}
          webhookError={connectSourceMutation.data.webhookError}
        />
      ) : null}

      {locked ? null : (
        <NewAppPreflight
          request={preflightRequest()}
          onAddStorage={(path) => {
            setValue(
              'volumes',
              [...(getValues('volumes') ?? []), { name: '', path }],
              { shouldDirty: true },
            )
          }}
        />
      )}

      <ModalFooter
        status={
          <WhyDisabled
            reasons={[
              envBlocked && 'env',
              !locked &&
                !k8sTarget.enabled &&
                database.problem !== null &&
                'database',
            ]}
          />
        }
      >
        <CopyCommandButton command={command} />
        <Button
          type="submit"
          form={formId}
          disabled={
            busy ||
            envBlocked ||
            (!locked && !k8sTarget.enabled && database.problem !== null)
          }
        >
          {createApp.isPending || addDatabase.pending
            ? tp('more.git.creating')
            : connectSourceMutation.isPending
              ? tp('more.git.connecting')
              : buildMutation.isPending
                ? tp('more.git.building')
                : locked
                  ? tp('more.git.retry')
                  : tp('more.git.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
