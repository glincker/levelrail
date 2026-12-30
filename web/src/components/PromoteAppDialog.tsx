import { lazy, Suspense, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import type { DialogControl } from './dialogControl'
import { RocketGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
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
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { toast } from '@/components/ui/toast'
import { useEnvironmentListOptional } from '../queries/environments'
import { useAppListOptional } from '../queries/apps'
import {
  isPendingPromoteApproval,
  isScheduledPromotion,
  usePromoteApp,
  usePromotePreview,
} from '../queries/promote'
import { ApiError } from '../lib/apiError'
import type { PromotePreviewResource } from '../types/promote'
import { PresetCards } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { ProtectedEnvironmentNotice } from './ProtectedEnvironmentNotice'
import { PromotePlan } from './PromotePlan'
import { PromoteSummary } from './PromoteSummary'
import { AutoPromoteCard } from './AutoPromoteCard'
import {
  ScheduleDeployField,
  type ScheduleDeployValue,
} from './deploy/ScheduleDeployField'
import { ScheduledPromotions } from './deploy/ScheduledPromotions'
import { ConditionalPromote } from './deploy/ConditionalPromote'
import {
  defaultScheduleWhen,
  validateScheduleAt,
  type ScheduleAtError,
} from '../lib/scheduleAt'
import { formatDateTime } from '@/lib/formatDate'
import {
  EMPTY_PROMOTE_OPTIONS,
  promoteOptionsReady,
  promoteScheduleReady,
  type PromoteOptions,
} from '../lib/promoteOptions'

const PromoteSchemaLink = lazy(() =>
  import('./databases/home/PromoteSchemaLink').then((m) => ({
    default: m.PromoteSchemaLink,
  })),
)

// Sentinel for "let the server auto-detect the target app", the same
// reasoning PlacementFields.tsx's LOCAL_NODE_VALUE/NO_PROJECT_VALUE give:
// base-ui's Select can't use "" as a real item value, but the promote
// request treats an empty target as "auto-detect".
const AUTO_DETECT_VALUE = '__auto__'

// PromoteAppDialog is "apps promote" (cmd/levelrail-cli/apps_promote.go)
// and POST/GET /api/v1/apps/{name}/promote[/preview]
// (internal/api/promote.go) surfaced on the dashboard: pick a sibling
// environment in this app's project, see which app there would receive
// this app's current image and what would change, then confirm. Target
// app is auto-discovered when exactly one app in the picked environment
// belongs to the project; the optional field below only matters when
// that's ambiguous (internal/api/promote.go's resolvePromotion), the
// same disambiguation the CLI's own --target flag offers.
export function PromoteAppDialog({
  appName,
  projectId,
  control,
}: {
  appName: string
  projectId?: string
  control?: DialogControl
}) {
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const tx = useUntypedNamespaceT('envDialogs')
  const navigate = useNavigate()
  const [chosenEnvironmentId, setChosenEnvironmentId] = useState<string | null>(
    null,
  )
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [target, setTarget] = useState('')
  const [ackProtected, setAckProtected] = useState(false)
  const [options, setOptions] = useState<PromoteOptions>(EMPTY_PROMOTE_OPTIONS)
  const [schedule, setSchedule] = useState<ScheduleDeployValue>(() => ({
    enabled: false,
    when: defaultScheduleWhen(Date.now()),
  }))
  const [scheduleError, setScheduleError] = useState<ScheduleAtError | null>(
    null,
  )

  const environmentList = useEnvironmentListOptional(projectId ?? '')
  const environments = environmentList.data ?? []
  // The closed dialog stays mounted on the overview, so wait for it to open.
  const appList = useAppListOptional(open)
  // The next environment after this app's own, in list order, is the usual promote target.
  const ownEnvironmentId = (appList.data ?? []).find(
    (a) => a.name === appName,
  )?.environment_id
  const ownIndex = environments.findIndex((e) => e.id === ownEnvironmentId)
  const recommendedEnvironmentId =
    ownIndex >= 0 ? environments[ownIndex + 1]?.id : undefined
  const environmentId = chosenEnvironmentId ?? recommendedEnvironmentId ?? ''
  const preview = usePromotePreview(appName, environmentId, target)
  const promote = usePromoteApp(appName)
  const selectedEnvironment = environments.find((e) => e.id === environmentId)

  // The same disambiguation set resolvePromotion itself uses when target
  // is left blank (internal/api/promote.go): siblings in this app's
  // project tagged with the picked environment, excluding appName since
  // it can't promote onto itself.
  const candidateApps = (appList.data ?? []).filter(
    (a) =>
      a.name !== appName &&
      a.project_id === projectId &&
      a.environment_id === environmentId,
  )

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setChosenEnvironmentId(null)
      setAdvancedOpen(false)
      setTarget('')
      setAckProtected(false)
      setOptions(EMPTY_PROMOTE_OPTIONS)
      setSchedule({ enabled: false, when: defaultScheduleWhen(Date.now()) })
      setScheduleError(null)
      promote.reset()
    }
  }

  function handlePromote() {
    const base = { to: environmentId, target, confirm: ackProtected }
    let input: Parameters<typeof promote.mutate>[0] = { ...base, ...options }
    if (schedule.enabled) {
      const { error, iso } = validateScheduleAt(schedule.when, Date.now())
      setScheduleError(error)
      if (error) return
      input = { ...base, includeEnv: options.includeEnv, runAt: iso }
    }
    promote.mutate(input, {
      onSuccess: (result) => {
        handleOpenChange(false)
        if (isScheduledPromotion(result)) {
          toast.add({
            title: tx('promote.toastScheduledTitle', {
              target: result.scheduled.service_name,
            }),
            description: tx('promote.toastScheduledDescription', {
              when: formatDateTime(new Date(result.scheduled.run_at)),
            }),
            type: 'success',
          })
          return
        }
        if (isPendingPromoteApproval(result)) {
          toast.add({
            title: tx('promote.toastPendingTitle'),
            description: tx('promote.toastPendingDescription'),
            type: 'info',
          })
          return
        }
        toast.add({
          title: tx('promote.toastDoneTitle', {
            app: appName,
            target: result.name,
          }),
          description: tx('promote.toastDoneDescription', {
            image: result.image,
          }),
          type: 'success',
          actionProps: {
            children: tx('promote.watchDeploy'),
            onClick: () =>
              void navigate({
                to: '/apps/$name/deploys',
                params: { name: result.name },
              }),
          },
        })
      },
    })
  }

  // With nothing to promote into, the server's text names an env id and a query parameter.
  const noTargetApp =
    !target && appList.data !== undefined && candidateApps.length === 0
  const previewErrorMessage =
    preview.error instanceof ApiError
      ? noTargetApp
        ? tx('promote.noCandidates')
        : preview.error.message
      : undefined
  const isNoop = preview.data ? preview.data.changes.length === 0 : false
  const ready = (p: PromotePreviewResource) =>
    schedule.enabled ? promoteScheduleReady(p) : promoteOptionsReady(p, options)
  const needsOverride = preview.data ? !ready(preview.data) : false

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        control?.hideTrigger ? null : (
          <DialogTrigger
            render={<Button type="button" variant="outline" size="sm" />}
          >
            <RocketGlassIcon className="size-5" aria-hidden="true" />
            {tx('promote.trigger')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{tx('promote.title', { name: appName })}</DialogTitle>
          <DialogDescription>{tx('promote.description')}</DialogDescription>
        </ModalHeader>

        {!projectId ? (
          <p className="text-sm text-muted-foreground">
            {tx('promote.noProject')}
          </p>
        ) : environmentList.isError && !environmentList.data ? (
          <LoadError
            error={environmentList.error}
            onRetry={() => void environmentList.refetch()}
          />
        ) : environments.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {tx('promote.noEnvironments')}
          </p>
        ) : (
          <RecommendFirstShell
            bare
            label={tx('promote.formLabel')}
            advancedOpen={advancedOpen || needsOverride}
            onAdvancedChange={setAdvancedOpen}
            advancedLabel={tx('promote.advanced')}
            onSubmit={() => undefined}
            recommended={
              <div className="space-y-3">
                <PresetCards
                  ariaLabel={tx('promote.environment')}
                  className="grid-cols-2 sm:grid-cols-3 lg:grid-cols-3"
                  value={environmentId}
                  onChange={(id) => {
                    setChosenEnvironmentId(id)
                    setTarget('')
                    setAckProtected(false)
                  }}
                  cards={environments.map((e) => ({
                    id: e.id,
                    label: e.name,
                    caption: e.protected
                      ? tx('promote.captionProtected')
                      : e.id === recommendedEnvironmentId
                        ? tx('promote.captionNext')
                        : tx('promote.captionOther'),
                  }))}
                />

                {environmentId && preview.isPending ? (
                  <p className="text-sm text-muted-foreground">
                    {tx('promote.loading')}
                  </p>
                ) : null}

                {environmentId && previewErrorMessage ? (
                  <p className="flex items-start gap-1.5 text-sm text-destructive">
                    <TriangleAlertGlassIcon
                      className="mt-0.5 size-6 shrink-0 text-tone-warning"
                      aria-hidden="true"
                    />
                    {previewErrorMessage}
                  </p>
                ) : null}

                {preview.data ? (
                  <div className="space-y-1 rounded-md border border-border p-2 text-sm">
                    <p className="text-muted-foreground">
                      {tx('promote.target')}:{' '}
                      <span className="text-foreground">
                        {preview.data.target_app}
                      </span>
                    </p>
                    {isNoop ? (
                      <p className="text-muted-foreground">
                        {tx('promote.noop')}
                      </p>
                    ) : null}
                    <PromoteSummary preview={preview.data} />
                    <Suspense fallback={null}>
                      <PromoteSchemaLink
                        sourceApp={preview.data.source_app}
                        targetApp={preview.data.target_app}
                      />
                    </Suspense>
                    {needsOverride ? (
                      <p role="status" className="text-xs text-tone-warning">
                        {schedule.enabled
                          ? tx('promote.scheduleBlocked')
                          : tx('promote.needsOverride')}
                      </p>
                    ) : null}
                  </div>
                ) : null}

                {preview.data && (!isNoop || options.includeEnv) ? (
                  <Suspense fallback={null}>
                    <ScheduleDeployField
                      value={schedule}
                      error={scheduleError}
                      onChange={(next) => {
                        setSchedule(next)
                        setScheduleError(null)
                      }}
                    />
                    {schedule.enabled ? (
                      <p className="pl-6 text-xs text-muted-foreground">
                        {tx('promote.scheduleNote')}
                        {selectedEnvironment?.protected
                          ? ` ${tx('promote.scheduleApproval')}`
                          : null}
                      </p>
                    ) : null}
                  </Suspense>
                ) : null}

                {preview.data ? (
                  <Suspense fallback={null}>
                    <ScheduledPromotions
                      targetApp={preview.data.target_app}
                      title={tx('promote.scheduledTitle', {
                        target: preview.data.target_app,
                      })}
                      enabled={open}
                    />
                    <ConditionalPromote
                      appName={appName}
                      to={environmentId}
                      target={preview.data.target_app}
                      confirm={ackProtected}
                      needsConfirm={selectedEnvironment?.protected ?? false}
                    />
                  </Suspense>
                ) : null}

                {selectedEnvironment?.protected ? (
                  <ProtectedEnvironmentNotice
                    id="promote-ack-protected"
                    environmentName={selectedEnvironment.name}
                    acknowledged={ackProtected}
                    onAcknowledgedChange={setAckProtected}
                  />
                ) : null}
              </div>
            }
            advanced={
              <div className="space-y-3">
                <Field>
                  <FieldLabel htmlFor="promote-target-app">
                    {tx('promote.targetApp')}
                  </FieldLabel>
                  <Select
                    value={target || AUTO_DETECT_VALUE}
                    onValueChange={(value) => {
                      setTarget(
                        value === AUTO_DETECT_VALUE ? '' : (value ?? ''),
                      )
                    }}
                  >
                    <SelectTrigger id="promote-target-app" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={AUTO_DETECT_VALUE}>
                        {tx('promote.autoDetect')}
                      </SelectItem>
                      {candidateApps.map((a) => (
                        <SelectItem key={a.name} value={a.name}>
                          {a.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {environmentId && candidateApps.length === 0 ? (
                    <FieldHint>{tx('promote.noCandidates')}</FieldHint>
                  ) : null}
                </Field>
                {preview.data ? (
                  <PromotePlan
                    preview={preview.data}
                    options={options}
                    onChange={setOptions}
                  />
                ) : null}
              </div>
            }
          />
        )}

        {projectId && environments.length > 0 ? (
          <AutoPromoteCard appName={appName} target={target} open={open} />
        ) : null}

        {promote.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon className="size-6 text-tone-warning" />
            <AlertDescription>{promote.error.message}</AlertDescription>
          </Alert>
        ) : null}

        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {tx('promote.cancel')}
          </Button>
          <Button
            type="button"
            disabled={
              !environmentId ||
              !preview.data ||
              (isNoop && !options.includeEnv) ||
              needsOverride ||
              promote.isPending ||
              (selectedEnvironment?.protected && !ackProtected)
            }
            onClick={handlePromote}
          >
            {promote.isPending
              ? tx(
                  schedule.enabled ? 'promote.scheduling' : 'promote.promoting',
                )
              : tx(
                  schedule.enabled
                    ? 'promote.scheduleSubmit'
                    : 'promote.submit',
                )}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
