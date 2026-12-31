// spec: e6f22eb887eb

import { CopyCommandButton } from './CopyCommandButton'
import { activeClient } from '../lib/cliCommand'
import { createDatabaseCommand } from '../lib/createCommands'
import { WhyDisabled } from './WhyDisabled'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import { useEffect, useState, useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Controller } from 'react-hook-form'
import { z } from 'zod'
import { Link, useNavigate } from '@tanstack/react-router'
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
import { ExistingVolumeError } from '../lib/apiError'
import {
  useCreateDatabase,
  useDatabases,
  useSetDatabaseBackupSchedule,
  type CreatedDatabase,
} from '../queries/databases'
import { useBackupTargetsOptional } from '../queries/backupTargets'
import {
  CreateDatabaseBackups,
  DEFAULT_BACKUP_SCHEDULE,
} from './CreateDatabaseBackups'
import { databaseNameProblem } from '../lib/formChecks'
import { FieldProblem } from './FieldProblem'
import { toast } from '@/components/ui/toast'
import { ExistingVolumePrompt } from './ExistingVolumePrompt'
import { DatabaseVersionPicker } from './databaseVersions/DatabaseVersionPicker'
import { NewerMajorHint } from './databaseVersions/NewerMajorHint'
import {
  useDatabaseEnginesOptional,
  useLatestDatabaseVersion,
} from '../queries/databaseEngines'
import { useNodeListOptional } from '../queries/nodes'
import { useProjectListOptional } from '../queries/projects'
import { useSystemStatusOptional } from '../queries/systemStatus'
import { FormErrorSummary } from '@/components/ui/form-error-summary'
import { useFormDraft } from '../hooks/useFormDraft'
import { useAppForm } from '../hooks/useAppForm'
import {
  buildCreateResourceSuccessHandler,
  resolveSubmittedNodeId,
  resolveSubmittedProjectId,
} from '../lib/createResourcePlacement'
import { CreateFormShell } from './CreateFormShell'
import { defaultCreateProject } from '../lib/createProject'
import { PostgresFlavorField } from './PostgresFlavorField'
import { QuotaReachedHint } from './teams/QuotaReachedHint'
import {
  CACHE_AUTH_MODES,
  CACHE_TLS_MODES,
  DEFAULT_CACHE_AUTH,
  DEFAULT_CACHE_TLS,
  cacheCreateOptions,
  isCacheEngine,
} from '@/lib/cacheAccess'
import { withFlavor, type PostgresFlavor } from '@/lib/databaseCatalog'
import {
  AUTO_NODE_VALUE,
  LOCAL_NODE_VALUE,
  NO_PROJECT_VALUE,
  NodeSelectField,
  ProjectSelectField,
} from './PlacementFields'
import { CREDENTIALED_ENGINES, isReservedName } from './databaseFlow/logic'
import i18n from '@/i18n'

// Presentation-only mapping from engine id to Docker Hub's official
// image slug, used solely to build the version field's "see available
// tags" link below. Not a source of truth for which engines exist
// (that's the /api/v1/database-engines registry this file already reads
// via useDatabaseEnginesOptional), so an id with no entry here just
// means the link is omitted, never a broken one. keydb has no entry
// deliberately: eqalpha/keydb isn't a Docker Hub "official image" (no
// hub.docker.com/_/<name> page to link to).
const DOCKER_HUB_OFFICIAL_IMAGE: Record<string, string> = {
  postgres: 'postgres',
  mysql: 'mysql',
  redis: 'redis',
  mongodb: 'mongo',
  mariadb: 'mariadb',
}

// Matches validateDatabaseResource (internal/api/databases.go): name/
// engine/version all required. engine is a plain non-empty string, not
// a fixed literal union: the real set of valid engines lives in
// internal/store/database_engines.yaml (GET /api/v1/database-engines,
// see queries/databaseEngines.ts), so this schema deliberately doesn't
// hardcode a second copy of that list just to type-check a string. This
// is client-side fast feedback only either way, same reasoning
// createAppSchema's own comment gives: the real request still goes out
// on submit and the real response (including a 409 on a duplicate name,
// or an unrecognized engine) is what onSubmit below shows.
const createDatabaseSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, { error: () => i18n.t('databases:createForm.nameRequired') }),
    engine: z
      .string()
      .trim()
      .min(1, { error: () => i18n.t('databases:createForm.engineRequired') }),
    version: z
      .string()
      .trim()
      .min(1, { error: () => i18n.t('databases:createForm.versionRequired') }),
    // Optional target node id, empty string means the local node. Only
    // ever populated from the Select below, which only ever offers real
    // node ids or the local sentinel, so no further validation is needed
    // beyond what the Select already constrains it to.
    node: z.string().optional(),
    // Optional project id, same shape as node above.
    project: z.string().optional(),
    // Redis, Valkey and KeyDB only, ignored for other engines on submit.
    tls: z.string().optional(),
    auth: z.string().optional(),
  })
  .superRefine((v, ctx) => {
    if (isReservedName(v.engine, v.name)) {
      ctx.addIssue({
        code: 'custom',
        path: ['name'],
        message: i18n.t('flow.errors.name.reserved', { ns: 'databases' }),
      })
    }
  })

type CreateDatabaseFormInput = z.input<typeof createDatabaseSchema>
type CreateDatabaseFormOutput = z.output<typeof createDatabaseSchema>

// The name/engine/version(/node) field set and its submit logic,
// factored out of what used to be CreateDatabaseDialog's own body so
// the exact same validation/mutation code backs both that standalone
// dialog and CreateResourceWizard's step 2 Postgres/Redis paths.
//
// Honesty note carried over from the original component's own doc
// comment, updated now that secrets management exists: creating a
// postgres or mysql database always succeeds here, but the
// reconciler still refuses to start either one until the control plane
// has a secrets master key configured (internal/reconcile/database/
// controller.go's credentialsBlockedResult). Neither engine is hidden or
// disabled as an option, since the backend genuinely accepts the
// desired state either way; the inline warning below surfaces the risk
// up front instead of only after the fact on the detail page's status
// panel (ConditionsPanel.tsx's own CredentialsNotConfigured
// translation), and creation is never blocked on it, matching this
// codebase's level-triggered "create now, converges later" design (see
// the database controller's own package doc comment: 4.2 in the root
// plan document, reconcilers are idempotent and safe to interrupt, never
// a reason to gate creation on a fixable operator-side prerequisite).
export function CreateDatabaseFields({
  open,
  onCreated,
  engine,
  flavor,
}: {
  /** The owning dialog's own open state, used only to reset this
   *  form's local state on close. See CreateAppFields's identical prop
   *  for the full reasoning (base-ui's Dialog keeps content mounted
   *  through its own closing animation, so unmount can't be relied on
   *  to clear stale values). */
  open: boolean
  /** Called once the database has been created and navigation to its
   *  detail page has been kicked off. */
  onCreated: () => void
  /** When set, the engine is fixed and the Select below isn't
   *  rendered: CreateResourceWizard's step 1 already asked which engine
   *  as a separate card, so asking again via a dropdown in step 2 would
   *  be the same question twice. When omitted (the standalone
   *  CreateDatabaseDialog's own usage), the Select is shown exactly as
   *  it always was, letting the one dialog cover every registered
   *  engine. */
  engine?: string
  /** Pre-selects a Postgres extension image (version "<major>-<flavor>")
   *  when the wizard's picker card was a flavor card. */
  flavor?: PostgresFlavor | null
}) {
  const navigate = useNavigate()
  const formId = useId()
  const createDatabase = useCreateDatabase()
  const setSchedule = useSetDatabaseBackupSchedule()
  const backupTarget = useBackupTargetsOptional().data?.[0]
  const [autoBackup, setAutoBackup] = useState(true)
  // Optional convenience only, see useNodeListOptional's own doc
  // comment: a failure or empty list here must never block database
  // creation, so the node field below is simply not rendered rather
  // than surfacing a loading or error state of its own.
  const nodeList = useNodeListOptional()
  const nodes = nodeList.data ?? []
  // Optional convenience only, see useProjectListOptional's own doc
  // comment: a failure or empty list here must never block database
  // creation.
  const projectList = useProjectListOptional()
  const projects = projectList.data ?? []
  // Same optional-convenience treatment for the engine registry: when
  // `engine` is already fixed by the caller (the wizard's step 1), this
  // list is only consulted for the version placeholder below, not for
  // validity, so a slow/failed fetch degrades to "no placeholder
  // suggested" rather than blocking the form.
  const engineList = useDatabaseEnginesOptional()
  const engines = engineList.data ?? []
  // Optional convenience, same degrade-gracefully treatment as the
  // lists above: see useSystemStatusOptional's own doc comment
  // (queries/systemStatus.ts). Only ever used to decide whether to show
  // the credentials warning below, never to gate submission.
  const systemStatus = useSystemStatusOptional()
  // Node/project placement is a real option but not one a first-time
  // database needs, so it starts collapsed. Not reset on close, same
  // reasoning as CreateAppFields.tsx's identical toggle.
  const [showAdvanced, setShowAdvanced] = useState(false)
  // With several nodes the choice matters, so it is not hidden.
  const multiNode = nodes.length > 1
  const defaultValues: CreateDatabaseFormInput = {
    name: '',
    engine: engine ?? engines[0]?.id ?? '',
    version: '',
    node: AUTO_NODE_VALUE,
    project: defaultCreateProject() || NO_PROJECT_VALUE,
    tls: DEFAULT_CACHE_TLS,
    auth: DEFAULT_CACHE_AUTH,
  }
  const { t: td } = useTranslation('databases')
  const { t: tc } = useTranslation('common')
  const form = useAppForm<CreateDatabaseFormInput, CreateDatabaseFormOutput>(
    createDatabaseSchema,
    { defaultValues },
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
  const watchedEngine = watch('engine')
  const latest = useLatestDatabaseVersion(watchedEngine)
  const watchedVersion = watch('version')
  const databaseList = useDatabases(open)
  // The new database shows up in the list while the request is still settling.
  const nameProblem =
    createDatabase.isPending || createDatabase.isSuccess
      ? null
      : databaseNameProblem(
          watch('name').trim(),
          '',
          (databaseList.data ?? []).map((d) => d.name),
        )

  useEffect(() => {
    if (!open) {
      reset(defaultValues)
      createDatabase.reset()
    }
    // Only reacting to the dialog's open transition, not to reset/
    // createDatabase/defaultValues identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  // Elevates the version field's placeholder (the engine's own
  // documented default, from GET /api/v1/database-engines) into a real
  // pre-filled value the operator can still override, rather than
  // leaving it blank. Skipped once the operator has actually typed into
  // the field, or if a draft/restore already populated it (checked via
  // the live value, not dirtyFields: a restored value is set through
  // reset(), which never marks a field dirty).
  useEffect(() => {
    if (formState.dirtyFields.version) return
    if (getValues('version').trim() !== '') return
    const fallback = engines.find(
      (e) => e.id === watchedEngine,
    )?.default_version
    if (!fallback) return
    if (flavor) {
      setValue('version', withFlavor(fallback, flavor))
      return
    }
    // Wait for the latest lookup: pre-fill "latest" only when the control plane has it on.
    if (latest.isPending) return
    setValue('version', latest.data?.enabled ? 'latest' : fallback)
    // Only reacting to the engine changing or the engine registry
    // arriving, not to formState/getValues/setValue identity churn.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [watchedEngine, engines, latest.isPending, latest.data?.enabled])

  // Same pre-fill treatment for name: the engine's own id ("postgres",
  // "redis") is a real, renamable suggestion, not a fixed value.
  useEffect(() => {
    if (formState.dirtyFields.name) return
    if (getValues('name').trim() !== '') return
    if (watchedEngine) {
      setValue('name', watchedEngine)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [watchedEngine])

  // No secret field exists on this form: database credentials are
  // generated server-side, never collected here.
  const { restoredFromDraft, discardDraft, dismissDraftNotice, clearDraft } =
    useFormDraft({
      storageKey: `app-create-database-draft:${engine ?? (watchedEngine || 'unspecified')}${flavor ? `:${flavor}` : ''}`,
      open,
      watch,
      reset,
      defaultValues,
    })

  const finishCreate = buildCreateResourceSuccessHandler<CreatedDatabase>({
    resourceLabel: 'Database',
    clearDraft,
    onCreated,
    onNavigate: (name) => {
      void navigate({ to: '/databases/$name', params: { name } })
    },
  })
  // mutateAsync, since the dialog closes before the schedule is saved.
  const scheduleBackups = (name: string, targetId: string) =>
    setSchedule
      .mutateAsync({
        name,
        targetId,
        schedule: DEFAULT_BACKUP_SCHEDULE,
        retain: 0,
        retainDays: 0,
      })
      .catch((err: Error) => {
        toast.add({
          title: tc('createDatabaseBackups.failed', { name }),
          description: err.message,
          type: 'error',
        })
      })
  const onSuccess = (created: CreatedDatabase) => {
    finishCreate(created)
    if (autoBackup && backupTarget) {
      void scheduleBackups(created.name, backupTarget.id)
    }
    const resolved = created.version_resolution?.version
    if (resolved) {
      toast.add({
        title: td('latestVersion.resolved', { version: resolved }),
        type: 'info',
      })
    }
  }

  const onSubmit = handleSubmit((values) => {
    if (nameProblem) return
    const nodeId = values.node ?? LOCAL_NODE_VALUE
    createDatabase.mutate(
      {
        name: values.name.trim(),
        engine: values.engine,
        version: values.version.trim(),
        // Sent directly, same "safe at create time" reasoning
        // CreateAppFields' own onSubmit comment gives.
        project_id: resolveSubmittedProjectId(values.project),
        // Only sent once the operator has actually opened the advanced
        // panel, the same reasoning CreateAppFields' own onSubmit
        // comment gives: node_id left undefined otherwise lets the
        // server auto-place this database via simple spread scheduling.
        node_id: resolveSubmittedNodeId(showAdvanced || multiNode, nodeId),
        ...cacheCreateOptions(values.engine, values.tls, values.auth),
      },
      { onSuccess },
    )
  })

  const chooseExistingVolume = (choice: 'reuse' | 'discard') => {
    if (!createDatabase.variables) return
    createDatabase.mutate(
      { ...createDatabase.variables, existing_volume: choice },
      { onSuccess },
    )
  }

  const current = watch()
  const cache = cacheCreateOptions(current.engine, current.tls, current.auth)
  const command =
    createDatabaseSchema.safeParse(current).success && nameProblem === null
      ? createDatabaseCommand(activeClient(), {
          name: current.name.trim(),
          engine: current.engine,
          version: current.version.trim(),
          nodeId: resolveSubmittedNodeId(
            showAdvanced || multiNode,
            current.node ?? LOCAL_NODE_VALUE,
          ),
          tls: cache.tls,
          passwordMode: cache.auth,
          projectId: resolveSubmittedProjectId(current.project),
          backup:
            autoBackup && backupTarget
              ? {
                  schedule: DEFAULT_BACKUP_SCHEDULE,
                  targetId: backupTarget.id,
                }
              : undefined,
        })
      : null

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
          name: { label: tc('formErrorSummary.name'), id: 'database-name' },
          engine: {
            label: tc('formErrorSummary.engine'),
            id: 'database-engine',
          },
          version: {
            label: tc('formErrorSummary.version'),
            id: 'database-version',
          },
        }}
      />
      {CREDENTIALED_ENGINES.has(watchedEngine) &&
      systemStatus.data?.secrets_configured === false ? (
        <div
          className={cn(
            'flex items-start gap-2 rounded-lg border p-2.5',
            TONE.warning.soft,
            TONE.warning.border,
            TONE.warning.text,
          )}
        >
          <TriangleAlertGlassIcon className="mt-0.5 size-6 shrink-0 text-tone-warning" />
          <p className="text-sm">
            {td('createForm.noMasterKey')}{' '}
            <Link
              to="/settings/general"
              className="underline underline-offset-2"
            >
              {td('createForm.configureLink')}
            </Link>
            .
          </p>
        </div>
      ) : null}

      <div className="space-y-4">
        <FieldSectionLabel>{td('createForm.basics')}</FieldSectionLabel>
        <Field>
          <FieldLabel htmlFor="database-name">
            {td('createForm.name')}
          </FieldLabel>
          <Input
            id="database-name"
            placeholder={td('createForm.namePlaceholder')}
            aria-invalid={nameProblem !== null}
            {...register('name')}
          />
          <FieldProblem problem={nameProblem} />
          <FieldError errors={[formState.errors.name]} />
        </Field>

        {engine ? null : (
          <Field>
            <FieldLabel htmlFor="database-engine">
              {td('createForm.engine')}
            </FieldLabel>
            <Controller
              control={control}
              name="engine"
              render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger id="database-engine" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {engines.map((option) => (
                      <SelectItem key={option.id} value={option.id}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
            <FieldHint>{td('createForm.engineHint')}</FieldHint>
            <FieldError errors={[formState.errors.engine]} />
          </Field>
        )}

        <Field>
          <FieldLabel htmlFor="database-version">
            {td('createForm.version')}
          </FieldLabel>
          <DatabaseVersionPicker
            id="database-version"
            engine={watchedEngine}
            value={watchedVersion}
            placeholder={
              engines.find((e) => e.id === watchedEngine)?.default_version
            }
            onChange={(next) => {
              setValue('version', next, {
                shouldDirty: true,
                shouldValidate: formState.isSubmitted,
              })
            }}
          />
          {DOCKER_HUB_OFFICIAL_IMAGE[watchedEngine] ? (
            <FieldHint
              href={`https://hub.docker.com/_/${DOCKER_HUB_OFFICIAL_IMAGE[watchedEngine]}/tags`}
              linkText={td('createForm.seeVersions')}
            >
              {td('createForm.versionHint')}
            </FieldHint>
          ) : null}
          {watchedVersion.trim() === 'latest' ? (
            <FieldHint>
              {latest.data?.resolution
                ? td('latestVersion.resolved', {
                    version: latest.data.resolution.version,
                  })
                : td('latestVersion.pending')}
            </FieldHint>
          ) : null}
          {latest.data?.resolution?.skipped_newer_major &&
          watchedVersion.trim() !==
            latest.data.resolution.skipped_newer_major ? (
            <NewerMajorHint
              version={latest.data.resolution.skipped_newer_major}
              onUse={(next) => {
                setValue('version', next, {
                  shouldDirty: true,
                  shouldValidate: formState.isSubmitted,
                })
              }}
            />
          ) : null}
          <FieldError errors={[formState.errors.version]} />
        </Field>

        <CreateDatabaseBackups
          target={backupTarget}
          checked={autoBackup}
          onChange={setAutoBackup}
        />

        {watchedEngine === 'postgres' ? (
          <PostgresFlavorField
            version={watchedVersion}
            onVersionChange={(next) => {
              setValue('version', next, { shouldDirty: true })
            }}
          />
        ) : null}

        {isCacheEngine(watchedEngine) ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="database-tls">
                {td('cacheCreate.tls')}
              </FieldLabel>
              <Controller
                control={control}
                name="tls"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger id="database-tls" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {CACHE_TLS_MODES.map((mode) => (
                        <SelectItem key={mode} value={mode}>
                          {td(`cacheCreate.tlsMode.${mode}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="database-auth">
                {td('cacheCreate.auth')}
              </FieldLabel>
              <Controller
                control={control}
                name="auth"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger id="database-auth" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {CACHE_AUTH_MODES.map((mode) => (
                        <SelectItem key={mode} value={mode}>
                          {td(`cacheCreate.authMode.${mode}`)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
            </Field>
          </div>
        ) : null}

        {multiNode ? (
          <Controller
            control={control}
            name="node"
            render={({ field }) => (
              <NodeSelectField
                idPrefix="database"
                nodes={nodes}
                withAuto
                value={field.value ?? AUTO_NODE_VALUE}
                onValueChange={field.onChange}
                error={[formState.errors.node]}
              />
            )}
          />
        ) : null}
      </div>

      {nodes.length > 0 || projects.length > 0 ? (
        <button
          type="button"
          onClick={() => {
            setShowAdvanced((prev) => !prev)
          }}
          aria-expanded={showAdvanced}
          className="w-fit text-xs font-medium text-muted-foreground hover:text-foreground"
        >
          {showAdvanced
            ? td('createForm.hideAdvanced')
            : td('createForm.showAdvanced')}
        </button>
      ) : null}

      {showAdvanced ? (
        <div className="space-y-4 rounded-lg border border-dashed border-border p-3">
          {multiNode ? null : (
            <Controller
              control={control}
              name="node"
              render={({ field }) => (
                <NodeSelectField
                  idPrefix="database"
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
                idPrefix="database"
                projects={projects}
                value={field.value ?? NO_PROJECT_VALUE}
                onValueChange={field.onChange}
                error={[formState.errors.project]}
              />
            )}
          />
        </div>
      ) : null}

      {createDatabase.error instanceof ExistingVolumeError ? (
        <ExistingVolumePrompt
          volumes={createDatabase.error.volumes}
          pending={createDatabase.isPending}
          onChoose={chooseExistingVolume}
        />
      ) : createDatabase.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {createDatabase.error.message}
            <QuotaReachedHint error={createDatabase.error} />
          </AlertDescription>
        </Alert>
      ) : null}

      <ModalFooter
        status={
          <WhyDisabled
            reasons={[
              nameProblem !== null &&
                (current.name.trim() === '' ? 'name' : 'nameInvalid'),
            ]}
          />
        }
      >
        <CopyCommandButton command={command} />
        <Button
          type="submit"
          form={formId}
          disabled={createDatabase.isPending || nameProblem !== null}
        >
          {createDatabase.isPending
            ? td('createForm.creating')
            : td('createForm.create')}
        </Button>
      </ModalFooter>
    </CreateFormShell>
  )
}
