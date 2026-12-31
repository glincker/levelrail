import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { RecommendFirstShell } from '../schedule/RecommendFirstShell'
import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalHeader } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useDatabaseNameFree } from '../../hooks/useDatabaseNameFree'
import { ApiError, ExistingVolumeError } from '../../lib/apiError'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { useDockerDegradedPoll } from '../../queries/dockerIntegration'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { useDatabaseEnginesOptional } from '../../queries/databaseEngines'
import { useIsDemo } from '../../hooks/useDemo'
import { DemoSampleDatabaseResult } from '../demo/DemoSampleResults'
import { useCreateDatabase, useDatabases } from '../../queries/databases'
import { useDatabaseVersions } from '../../queries/databaseVersions'
import { useSystemStatusOptional } from '../../queries/systemStatus'
import { ExistingVolumePrompt } from '../ExistingVolumePrompt'
import { DatabaseVersionPicker } from '../databaseVersions/DatabaseVersionPicker'
import { Advanced, NO_PROJECT } from './Advanced'
import { Placement } from './Placement'
import { usePlacementNodes } from './usePlacementNodes'
import {
  AUTO_NODE,
  placementBlocksCreate,
  placementProblem,
  resolvePlacementNodeId,
  type BackupSetup,
} from './placementPick'
import { EngineCards, PresetCards } from './Pickers'
import {
  CREDENTIALED_ENGINES,
  DEFAULT_ENGINE,
  FALLBACK_ENGINES,
  PRESETS,
  SCHEDULES,
  SCHEDULE_LABEL,
  backupRetain,
  defaultPreset,
  pickVersion,
  presetResources,
  scheduleCron,
  suggestName,
  summaryKey,
  supportsBackups,
  validate,
  type DbValues,
  type ScheduleId,
} from './logic'
import { defaultCreateProject } from '../../lib/createProject'

function Hint({ children }: Readonly<{ children: React.ReactNode }>) {
  return <p className="text-xs text-muted-foreground">{children}</p>
}

export function DatabaseFlow({
  onClose,
  initialEngine: wanted,
}: Readonly<{ onClose: () => void; initialEngine?: string }>) {
  const { t } = useTranslation(['databases', 'dbPlacement'])
  const tx = useUntypedNamespaceT('databases')
  const navigate = useNavigate()
  const engineQuery = useDatabaseEnginesOptional()
  const engines = engineQuery.data?.length ? engineQuery.data : FALLBACK_ENGINES
  const existing = useDatabases()
  const taken = (existing.data ?? []).map((d) => d.name)
  const targetList = useBackupTargetsOptional().data
  const targets = targetList ?? []
  const systemStatus = useSystemStatusOptional()
  const create = useCreateDatabase()
  const placementNodes = usePlacementNodes()

  const initialEngine =
    engines.find((e) => e.id === wanted)?.id ??
    engines[0]?.id ??
    DEFAULT_ENGINE.id
  const [base, setValues] = useState<DbValues>({
    engine: initialEngine,
    version: '',
    name: '',
    backups: true,
    schedule: 'daily',
    preset: defaultPreset(initialEngine),
    placement: 'local',
    nodeId: AUTO_NODE,
    projectId: defaultCreateProject() || NO_PROJECT,
  })
  const [userName, setUserName] = useState<string | null>(null)
  const [userVersion, setUserVersion] = useState<string | null>(null)
  const [attempted, setAttempted] = useState(false)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const isDemo = useIsDemo()
  const [sample, setSample] = useState<{ name: string; engine: string } | null>(
    null,
  )
  const [nameBlurred, setNameBlurred] = useState(false)

  const engine = engines.find((e) => e.id === base.engine) ?? DEFAULT_ENGINE
  const versions = useDatabaseVersions(base.engine).data?.versions ?? []
  const values: DbValues = {
    ...base,
    version:
      userVersion ?? pickVersion('', false, versions, engine.default_version),
    name: userName ?? suggestName(base.engine, taken),
  }
  const target = targets[0]
  const backupsAvailable = target !== undefined

  const errors = validate(values, taken)
  const nameFree = useDatabaseNameFree(values.name, !errors.name)
  const serverTaken = nameFree === false
  const nameError = errors.name ?? (serverTaken ? 'taken' : undefined)
  const badFormat = errors.name === 'format'
  const showName =
    attempted || nameBlurred || badFormat || nameError === 'taken'
  const showVersion = attempted && errors.version

  const needBytes = presetResources(values.preset).memory_bytes ?? 0
  const backupSetup: BackupSetup = !supportsBackups(values.engine)
    ? 'unsupported'
    : targetList === undefined
      ? 'unknown'
      : target === undefined
        ? 'none'
        : target.provider === 'local'
          ? 'local'
          : 'remote'
  const problem = placementProblem(
    values.placement,
    values.nodeId,
    placementNodes,
    needBytes,
  )

  function patch(next: Partial<DbValues>) {
    setValues((prev) => ({ ...prev, ...next }))
  }

  function chooseEngine(id: string) {
    if (id === values.engine) return
    setUserVersion(null)
    patch({ engine: id, preset: defaultPreset(id) })
  }

  async function submit(volume?: 'reuse' | 'discard') {
    const name = values.name.trim()
    if (isDemo) {
      setSample({ name, engine: values.engine })
      return
    }
    try {
      await create.mutateAsync({
        name,
        engine: values.engine,
        version: values.version.trim(),
        project_id:
          values.projectId === NO_PROJECT ? undefined : values.projectId,
        // One node needs no explicit id, the server places it there anyway.
        node_id:
          values.placement === 'local' && placementNodes.length < 2
            ? undefined
            : resolvePlacementNodeId(
                values.placement,
                values.nodeId,
                placementNodes,
                needBytes,
              ),
        existing_volume: volume,
        resources: presetResources(values.preset),
        ...(target && values.backups && supportsBackups(values.engine)
          ? {
              backup_target_id: target.id,
              backup_schedule: scheduleCron(values.schedule),
              backup_retain: backupRetain(),
            }
          : {}),
      })
    } catch {
      return
    }
    toast.add({ title: t('flow.created', { name }), type: 'success' })
    onClose()
    void navigate({
      to: '/databases/$name/overview',
      params: { name },
      search: { created: '1' },
    })
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    if (placementBlocksCreate(values.placement) || problem) return
    if (Object.keys(errors).length > 0 || serverTaken) {
      setAttempted(true)
      return
    }
    void submit()
  }

  const dockerDown = useDockerDegradedPoll().data?.unresponsive === true
  const dockerDownError = new ApiError(503, t('flow.dockerDown'), {
    code: 'docker_unavailable',
  })
  const pending = create.isPending
  const volumeError =
    create.error instanceof ExistingVolumeError ? create.error : null
  const ready = values.name.trim() !== '' && values.version.trim() !== ''
  const summary = t(summaryKey(values, backupsAvailable), {
    engine: engine.label,
    version: values.version.trim(),
    name: values.name.trim(),
    memory: PRESETS.find((p) => p.id === values.preset)?.memoryMiB,
    schedule: t(SCHEDULE_LABEL[values.schedule]).toLowerCase(),
  })

  if (sample) {
    return (
      <DemoSampleDatabaseResult
        name={sample.name}
        engine={sample.engine}
        onClose={onClose}
      />
    )
  }

  return (
    <form
      noValidate
      onSubmit={onSubmit}
      className="flex min-h-0 min-w-0 flex-1 flex-col gap-4"
    >
      <ModalHeader>
        <DialogTitle>{t('flow.title')}</DialogTitle>
        <DialogDescription>{t('flow.description')}</DialogDescription>
      </ModalHeader>
      <div className="min-w-0">
        <RecommendFirstShell
          bare
          label={t('flow.title')}
          advancedOpen={advancedOpen || Boolean(showVersion)}
          onAdvancedChange={setAdvancedOpen}
          advancedLabel={tx('flow.optionsToggle')}
          onSubmit={() => undefined}
          recommended={
            <>
              <section className="min-w-0 space-y-2">
                <h3 className="text-sm font-medium">{t('flow.engine')}</h3>
                <EngineCards
                  engines={engines}
                  value={values.engine}
                  onChange={chooseEngine}
                />
                {CREDENTIALED_ENGINES.has(values.engine) &&
                systemStatus.data?.secrets_configured === false ? (
                  <Alert>
                    <TriangleAlertGlassIcon
                      className="text-tone-warning"
                      size="1.7em"
                      aria-hidden="true"
                    />
                    <AlertDescription>
                      {t('flow.secretsWarning')}{' '}
                      <Link
                        to="/settings/general"
                        className="underline underline-offset-2"
                      >
                        {t('flow.secretsLink')}
                      </Link>
                    </AlertDescription>
                  </Alert>
                ) : null}
              </section>
              <div className="min-w-0 space-y-1.5">
                <Label htmlFor="database-name">{t('flow.name')}</Label>
                <Input
                  id="database-name"
                  className="font-mono"
                  value={values.name}
                  autoComplete="off"
                  autoCapitalize="off"
                  spellCheck={false}
                  aria-invalid={showName && nameError ? true : undefined}
                  aria-describedby="database-name-msg"
                  onChange={(e) => {
                    setUserName(e.target.value)
                  }}
                  onBlur={() => {
                    setNameBlurred(true)
                  }}
                />
                <div id="database-name-msg">
                  {showName && nameError ? (
                    <p role="alert" className="text-xs text-destructive">
                      {t(`flow.errors.name.${nameError}`)}
                    </p>
                  ) : nameFree ? (
                    <p className="flex items-center gap-1 text-xs text-muted-foreground">
                      <CircleCheckGlassIcon
                        aria-hidden="true"
                        className="size-5 text-tone-success"
                      />
                      {t('flow.nameFree')}
                    </p>
                  ) : (
                    <Hint>{t('flow.nameHint')}</Hint>
                  )}
                </div>
              </div>
              <section className="min-w-0 space-y-2">
                <h3 className="text-sm font-medium">{t('flow.size')}</h3>
                <PresetCards
                  value={values.preset}
                  onChange={(preset) => {
                    patch({ preset })
                  }}
                />
                <Hint>{t('flow.sizeHint')}</Hint>
              </section>
              <p
                data-testid="database-summary"
                className="min-w-0 break-words rounded-md bg-muted px-3 py-2 text-sm text-foreground"
                aria-live="polite"
              >
                {ready ? summary : t('flow.summary.empty')}
              </p>
              {volumeError ? (
                <ExistingVolumePrompt
                  volumes={volumeError.volumes}
                  pending={pending}
                  onChoose={(choice) => {
                    void submit(choice)
                  }}
                />
              ) : create.isError ? (
                <ApiErrorAlert error={create.error} />
              ) : null}
              {dockerDown ? <ApiErrorAlert error={dockerDownError} /> : null}
              {problem ? (
                <p role="alert" className="text-xs text-destructive">
                  {problem.reason
                    ? t('dbPlacement:blocked', {
                        name: problem.name,
                        reason: t(`dbPlacement:reasons.${problem.reason}`),
                      })
                    : t('dbPlacement:autoNone')}
                </p>
              ) : null}
            </>
          }
          advanced={
            <div className="min-w-0 space-y-5">
              <div className="min-w-0 space-y-1.5">
                <Label htmlFor="database-version">{t('flow.version')}</Label>
                <DatabaseVersionPicker
                  id="database-version"
                  engine={values.engine}
                  value={values.version}
                  placeholder={engine.default_version}
                  onChange={(version) => {
                    setUserVersion(version)
                  }}
                />
                {showVersion ? (
                  <p role="alert" className="text-xs text-destructive">
                    {t('flow.errors.version.required')}
                  </p>
                ) : (
                  <Hint>{t('flow.versionHint')}</Hint>
                )}
              </div>
              {supportsBackups(values.engine) ? (
                <section className="min-w-0 space-y-3 rounded-lg border border-border p-3">
                  <div className="flex min-w-0 items-start justify-between gap-3">
                    <div className="min-w-0">
                      <Label htmlFor="database-backups">
                        {t('flow.backups')}
                      </Label>
                      <Hint>
                        {backupsAvailable ? (
                          t('flow.backupsHint')
                        ) : (
                          <>
                            {t('flow.noTarget')}{' '}
                            <Link
                              to="/settings/backup-targets"
                              className="underline underline-offset-2"
                            >
                              {t('flow.noTargetLink')}
                            </Link>
                          </>
                        )}
                      </Hint>
                    </div>
                    <Switch
                      id="database-backups"
                      checked={values.backups && backupsAvailable}
                      disabled={!backupsAvailable}
                      onCheckedChange={(backups) => {
                        patch({ backups })
                      }}
                    />
                  </div>
                  {values.backups && backupsAvailable ? (
                    <div className="min-w-0 space-y-1.5">
                      <Label htmlFor="database-schedule">
                        {t('flow.schedule')}
                      </Label>
                      <Select
                        value={values.schedule}
                        onValueChange={(v) => {
                          patch({ schedule: v ?? 'daily' })
                        }}
                      >
                        <SelectTrigger
                          id="database-schedule"
                          className="w-full"
                        >
                          <SelectValue>
                            {(v: ScheduleId) => t(SCHEDULE_LABEL[v])}
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          {SCHEDULES.map((s) => (
                            <SelectItem key={s.id} value={s.id}>
                              {t(SCHEDULE_LABEL[s.id])}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  ) : null}
                </section>
              ) : null}

              <Placement
                kind={values.placement}
                nodeId={values.nodeId}
                needBytes={needBytes}
                backup={backupSetup}
                onKind={(placement) => {
                  patch({ placement })
                }}
                onNode={(nodeId) => {
                  patch({ nodeId })
                }}
              />

              <Advanced
                projectId={values.projectId}
                onProject={(projectId) => {
                  patch({ projectId })
                }}
              />
            </div>
          }
          footer={
            <div className="flex w-full flex-wrap justify-end gap-2">
              <Button type="button" variant="outline" onClick={onClose}>
                {t('flow.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={
                  pending ||
                  badFormat ||
                  problem !== null ||
                  placementBlocksCreate(values.placement)
                }
              >
                {pending ? t('flow.submitting') : t('flow.submit')}
              </Button>
            </div>
          }
        />
      </div>
    </form>
  )
}
