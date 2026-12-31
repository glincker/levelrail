import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { EmptyState } from '@/components/ui/empty-state'
import { Button } from '@/components/ui/button'
import { useQueryClient } from '@tanstack/react-query'
import { SkeletonLine, SkeletonTile } from '@/components/kit'
import { HelpLink } from '@/components/HelpLink'
import { toast } from '@/components/ui/toast'
import {
  configFromForm,
  formFromConfig,
  validateForm,
  type LbFormState,
} from '../../lib/loadBalancer'
import {
  appLoadBalancerKeys,
  useAppLoadBalancer,
  useAppLoadBalancerStatus,
  useClearAppLoadBalancer,
  useSetAppLoadBalancer,
  type LoadBalancerConfig,
  type LoadBalancerResource,
} from '../../queries/appLoadBalancer'
import {
  isUnsupported,
  RateLimitError,
  useLoadBalancerHistory,
  useRunLoadBalancerCheck,
  useSetUpstreamAdminState,
  type AdminState,
  type LiveUpstream,
} from '../../queries/loadBalancerLive'
import { ChangeSummaryBar } from './ChangeSummaryBar'
import { ExportTabs } from './ExportTabs'
import { LbConfigure } from './LbConfigure'
import { LbEmptyState } from './LbEmptyState'
import { LbHeader } from './LbHeader'
import { LbImportDialog } from './LbImportDialog'
import { LbMetrics } from './LbMetrics'
import { LbNodeDrawer } from './LbNodeDrawer'
import { LbSuggestions } from './LbSuggestions'
import { LbTopology } from './LbTopology'
import { LbUpstreamTable } from './LbUpstreamTable'
import { RemoveDialog } from './RemoveDialog'
import { predictEffect, summarizeChanges } from './changes'
import { rollupPool } from './rollup'
import { computeSuggestions, type LbSuggestion } from './suggestions'
import { formFromPreset, type LbPreset } from './presets'

interface Props {
  appName: string
  replicas: number
  onSetReplicas?: () => void
}

function Loading() {
  const { t } = useTranslation('statePlaceholders')
  return (
    <div
      className="space-y-4"
      aria-busy="true"
      aria-label={t('lb.page.loading')}
    >
      <SkeletonLine width="40%" />
      <SkeletonTile className="h-48" />
      <SkeletonTile className="h-32" />
    </div>
  )
}

export function LoadBalancerPage({ appName, replicas, onSetReplicas }: Props) {
  const { t } = useTranslation('statePlaceholders')
  const { t: tc } = useTranslation('common')
  const resource = useAppLoadBalancer(appName)
  const configured = resource.data?.configured ?? false
  const status = useAppLoadBalancerStatus(appName, configured)
  const history = useLoadBalancerHistory(appName, configured)
  const save = useSetAppLoadBalancer(appName)
  const queryClient = useQueryClient()
  const queue = useRef<Promise<unknown>>(Promise.resolve())
  const clear = useClearAppLoadBalancer(appName)
  const check = useRunLoadBalancerCheck(appName)
  const admin = useSetUpstreamAdminState(appName)

  const [draft, setDraft] = useState<LbFormState | null>(null)
  const [presetNote, setPresetNote] = useState('')
  const [paused, setPaused] = useState(false)
  const [selected, setSelected] = useState<string | null>(null)
  const [configOpen, setConfigOpen] = useState(false)
  const [exportOpen, setExportOpen] = useState(false)
  const [removeOpen, setRemoveOpen] = useState(false)
  const [importOpen, setImportOpen] = useState(false)
  const [cooldown, setCooldown] = useState(0)
  const [checkNote, setCheckNote] = useState('')
  const [dismissed, setDismissed] = useState<Set<string>>(new Set())
  const [pendingSuggestion, setPendingSuggestion] = useState<string | null>(
    null,
  )

  useEffect(() => {
    if (cooldown <= 0) return
    const id = window.setTimeout(() => setCooldown((c) => c - 1), 1000)
    return () => window.clearTimeout(id)
  }, [cooldown])

  const savedConfig = resource.data?.config
  const savedForm = useMemo(
    () => formFromConfig(savedConfig, replicas),
    [savedConfig, replicas],
  )
  const form = draft ?? savedForm
  const errors = validateForm(form)
  const chips = summarizeChanges(savedForm, form)
  const dirty = draft !== null && chips.length > 0

  const upstreams: LiveUpstream[] = useMemo(
    () =>
      (status.data?.upstreams ?? []).map((u) => ({
        ...u,
        admin_state:
          (u as LiveUpstream).admin_state ??
          history.byId.get(u.id)?.admin_state,
      })),
    [status.data, history.byId],
  )
  const rollup = rollupPool(upstreams)
  const algorithm = status.data?.algorithm ?? form.algorithm

  const suggestions = useMemo(
    () =>
      configured && !draft
        ? computeSuggestions({
            config: savedConfig ?? {},
            replicas,
            upstreams,
            history: history.data,
          }).filter((s) => !dismissed.has(s.id))
        : [],
    [
      configured,
      draft,
      savedConfig,
      replicas,
      upstreams,
      history.data,
      dismissed,
    ],
  )

  if (resource.isLoading) return <Loading />
  if (resource.isError) {
    return (
      <EmptyState
        kind="error"
        icon={<TriangleAlertGlassIcon className="size-5" aria-hidden="true" />}
        title={t('loadBalancerPage.loadError')}
        description={resource.error.message}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              void resource.refetch()
            }}
          >
            {tc('routeError.unreachable.retry')}
          </Button>
        }
      />
    )
  }

  function saveConfig(
    config: LoadBalancerConfig,
    title: string,
    undo?: LoadBalancerConfig,
  ) {
    save.mutate(config, {
      onSuccess: () => {
        setDraft(null)
        setPresetNote('')
        toast.add({
          title,
          description: t('lb.page.reconcilerNote'),
          type: 'success',
          actionProps: undo
            ? { children: t('lb.page.undo'), onClick: () => save.mutate(undo) }
            : undefined,
        })
      },
      onError: (error) =>
        toast.add({
          title: t('lb.page.saveError'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  function applyPreset(preset: LbPreset) {
    setDraft(formFromPreset(preset, replicas))
    setPresetNote(preset.note ?? '')
    setConfigOpen(true)
  }

  function applySuggestion(s: LbSuggestion) {
    if (!s.apply) {
      onSetReplicas?.()
      return
    }
    const apply = s.apply
    setPendingSuggestion(s.id)
    queue.current = queue.current
      .catch(() => undefined)
      .then(async () => {
        const before =
          queryClient.getQueryData<LoadBalancerResource>(
            appLoadBalancerKeys.detail(appName),
          )?.config ?? {}
        try {
          await save.mutateAsync(apply(before))
          toast.add({
            title: t('lb.page.applied', { title: s.title }),
            type: 'success',
            actionProps: {
              children: t('lb.page.undo'),
              onClick: () => save.mutate(before),
            },
          })
        } catch (error) {
          toast.add({
            title: t('lb.page.applyError'),
            description:
              error instanceof Error
                ? error.message
                : t('lb.page.unknownError'),
            type: 'error',
          })
        } finally {
          setPendingSuggestion(null)
        }
      })
  }

  function runCheck() {
    check.mutate(undefined, {
      onSuccess: ({ results, note }) => {
        setCheckNote(note ?? '')
        const ok = results.filter((r) => r.ok).length
        toast.add({
          title: t('lb.page.checkFinished', { ok, total: results.length }),
          type: ok === results.length ? 'success' : 'warning',
        })
      },
      onError: (error) => {
        if (error instanceof RateLimitError) {
          setCooldown(error.retryAfter)
          return
        }
        toast.add({
          title: isUnsupported(error)
            ? t('lb.page.checkUnavailable')
            : t('lb.page.checkFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  function setAdmin(id: string, state: AdminState) {
    admin.mutate(
      { id, admin_state: state },
      {
        onError: (error) =>
          toast.add({
            title: t('lb.page.adminError'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  function remove() {
    clear.mutate(undefined, {
      onSuccess: () => {
        setRemoveOpen(false)
        setDraft(null)
        toast.add({
          title: t('lb.page.removed'),
          description: t('lb.page.removedHint', { app: appName }),
          type: 'success',
        })
      },
      onError: (error) =>
        toast.add({
          title: t('lb.page.removeError'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  const importDialog = (
    <LbImportDialog
      appName={appName}
      open={importOpen}
      onOpenChange={setImportOpen}
    />
  )

  if (!configured && !draft) {
    return (
      <>
        {importDialog}
        <LbEmptyState
          onImport={() => setImportOpen(true)}
          replicas={replicas}
          creating={save.isPending}
          onCreate={(p) =>
            saveConfig(
              { ...p.config, active_health: undefined },
              t('lb.page.created'),
            )
          }
          onPreset={applyPreset}
        />
      </>
    )
  }

  const bar = dirty ? (
    <ChangeSummaryBar
      chips={chips}
      effect={[predictEffect(form, chips), presetNote]
        .filter(Boolean)
        .join(' ')}
      blocker={Object.values(errors)[0]}
      saving={save.isPending}
      creating={!configured}
      onSave={() =>
        saveConfig(
          configFromForm(form),
          configured ? t('lb.page.saved') : t('lb.page.created'),
        )
      }
      onRevert={() => {
        setDraft(null)
        setPresetNote('')
        save.reset()
      }}
    />
  ) : null

  return (
    <div className="space-y-5">
      {importDialog}
      {configured ? (
        <>
          <LbHeader
            rollup={rollup}
            algorithm={algorithm}
            checkSupported={history.supported}
            checking={check.isPending}
            cooldown={cooldown}
            checkNote={checkNote}
            onCheck={runCheck}
            onExport={() => setExportOpen(true)}
            onImport={() => setImportOpen(true)}
            onRemove={() => setRemoveOpen(true)}
          />
          {status.isLoading ? (
            <SkeletonTile className="h-48" />
          ) : status.isError ? (
            <EmptyState
              kind="error"
              icon={
                <TriangleAlertGlassIcon className="size-5" aria-hidden="true" />
              }
              title={t('loadBalancerPage.statusError')}
              description={status.error.message}
              action={
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    void status.refetch()
                  }}
                >
                  {tc('routeError.unreachable.retry')}
                </Button>
              }
            />
          ) : (
            <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_220px]">
              <LbTopology
                upstreams={upstreams}
                algorithm={algorithm}
                paused={paused}
                onPausedChange={setPaused}
                onSelect={setSelected}
              />
              <LbMetrics
                upstreams={upstreams}
                rollup={rollup}
                history={history.byId}
              />
            </div>
          )}
          <LbSuggestions
            items={suggestions}
            pendingId={pendingSuggestion}
            onApply={applySuggestion}
            onDismiss={(id) => setDismissed((d) => new Set(d).add(id))}
          />
          {upstreams.length > 0 ? (
            <LbUpstreamTable
              upstreams={upstreams}
              algorithm={algorithm}
              history={history.byId}
              historySupported={history.supported}
              onOpen={setSelected}
              onAdmin={setAdmin}
            />
          ) : null}
        </>
      ) : (
        <header>
          <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
            {t('lb.page.newTitle')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t('lb.page.newHint')}
          </p>
        </header>
      )}

      <LbConfigure
        form={form}
        errors={errors}
        onChange={(patch) => setDraft({ ...form, ...patch })}
        open={configOpen}
        onOpenChange={setConfigOpen}
        onPreset={applyPreset}
      />
      {bar}

      {configured ? (
        <section
          aria-label={t('lb.export.section')}
          className="space-y-3 rounded-2xl border p-4"
        >
          <button
            type="button"
            aria-expanded={exportOpen}
            onClick={() => setExportOpen(!exportOpen)}
            className="min-h-(--glinr-control-h) rounded-lg px-1 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/60"
          >
            {t('lb.export.toggle')}
          </button>
          {exportOpen ? <ExportTabs appName={appName} /> : null}
        </section>
      ) : null}
      <div className="flex justify-end">
        <HelpLink path="/load-balancing" label={t('lb.page.guide')} />
      </div>

      <LbNodeDrawer
        upstream={upstreams.find((u) => u.id === selected)}
        history={selected ? history.byId.get(selected) : undefined}
        algorithm={algorithm}
        allUpstreams={upstreams}
        historySupported={history.supported}
        pending={admin.isPending}
        onClose={() => setSelected(null)}
        onAdmin={setAdmin}
      />
      <RemoveDialog
        appName={appName}
        open={removeOpen}
        pending={clear.isPending}
        onOpenChange={setRemoveOpen}
        onConfirm={remove}
      />
    </div>
  )
}
