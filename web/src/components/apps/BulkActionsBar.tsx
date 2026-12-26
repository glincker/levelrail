import { NativeSelect } from '@/components/ui/native-select'
import '@/styles/material.css'
import { lazy, Suspense, useEffect, useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  PauseGlassIcon,
  PlayGlassIcon,
  RefreshCwGlassIcon,
  RocketGlassIcon,
  TriangleAlertGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import {
  postBulk,
  type BulkAction,
  type BulkAppResult,
  type BulkResponse,
  parseScaleValue,
  parseResourceValue,
  isResourceAction,
} from '../../queries/appsBulk'
import { appKeys } from '../../queries/apps'
import { SleepBulkActions } from '../sleep/SleepBulkActions'
import { TruncatedText } from '@/components/ui/TruncatedText'

const CopySettingsDialog = lazy(() =>
  import('./CopySettingsDialog').then((m) => ({
    default: m.CopySettingsDialog,
  })),
)

type OwnAction =
  'scale' | 'rollback' | 'set-memory' | 'set-cpu' | 'set-env' | 'apply-pending'

const PRIMARY: {
  value: Exclude<BulkAction, OwnAction>
  icon: typeof PlayGlassIcon
}[] = [
  { value: 'restart', icon: RefreshCwGlassIcon },
  { value: 'redeploy', icon: RocketGlassIcon },
  { value: 'stop', icon: PauseGlassIcon },
]

// Less frequent actions stay reachable from one select so the bar keeps one row.
const MORE: { value: BulkAction; needsValue: boolean }[] = [
  { value: 'start', needsValue: false },
  { value: 'apply-pending', needsValue: false },
  { value: 'update-image', needsValue: false },
  { value: 'add-tag', needsValue: true },
  { value: 'remove-tag', needsValue: true },
  { value: 'set-environment', needsValue: true },
  { value: 'move-to-project', needsValue: true },
  { value: 'scale', needsValue: true },
  { value: 'set-memory', needsValue: true },
  { value: 'set-cpu', needsValue: true },
  { value: 'set-env', needsValue: true },
  { value: 'rollback', needsValue: false },
  { value: 'rebuild-base-image', needsValue: false },
  { value: 'delete', needsValue: false },
]

type ValueAction =
  'add-tag' | 'remove-tag' | 'set-environment' | 'move-to-project'

const DISRUPTIVE = new Set<BulkAction>(['stop', 'delete', 'rollback'])

// Labels of the scale, rollback and resource verbs live in their own namespaces.
const isOwnAction = (a: BulkAction): a is OwnAction =>
  a === 'scale' ||
  a === 'rollback' ||
  a === 'apply-pending' ||
  isResourceAction(a)

const ownLabelKey = (a: OwnAction) =>
  isResourceAction(a)
    ? (`appBulkResources:action.${a}` as const)
    : a === 'apply-pending'
      ? (`appPendingFleet:action.${a}` as const)
      : (`appBulkScale:action.${a}` as const)

// Request fields a typed value turns into; empty when the action takes none.
const valueFields = (action: BulkAction, value: string) =>
  (action === 'scale'
    ? parseScaleValue(value)
    : isResourceAction(action)
      ? parseResourceValue(action, value)
      : null) ?? {}

const STATUS_STYLE: Record<BulkAppResult['status'], string> = {
  ok: 'text-tone-success',
  would_apply: 'text-foreground',
  denied: 'text-destructive',
  not_found: 'text-destructive',
  skipped: 'text-tone-warning',
  error: 'text-destructive',
}

function ResultList({ results }: { results: BulkAppResult[] }) {
  const { t } = useTranslation(['appRows', 'appBulkResources'])
  return (
    <ul
      aria-label={t('bulkBar.resultsLabel')}
      className="max-h-64 divide-y divide-border overflow-auto rounded-md border border-border text-sm"
    >
      {results.map((r) => (
        <li
          key={r.name}
          className="flex flex-wrap items-baseline gap-x-2 px-3 py-1.5"
        >
          <TruncatedText
            as="span"
            text={r.name}
            className="min-w-0 flex-1 truncate font-medium"
          />
          <span className={STATUS_STYLE[r.status]}>
            {t(`bulkBar.status.${r.status}`)}
          </span>
          {r.before !== undefined && r.after !== undefined ? (
            <TruncatedText
              as="span"
              text={t('appBulkResources:change', {
                before: r.before,
                after: r.after,
              })}
              className="w-full truncate text-xs text-muted-foreground sm:w-auto sm:max-w-[45%]"
            />
          ) : null}
          {r.message && r.before === undefined ? (
            <TruncatedText
              as="span"
              text={r.message}
              className="w-full truncate text-xs text-muted-foreground sm:w-auto sm:max-w-[45%]"
            />
          ) : null}
        </li>
      ))}
    </ul>
  )
}

export function BulkDialog({
  action,
  value,
  names,
  onClose,
}: {
  action: BulkAction
  value: string
  names: string[]
  onClose: (applied: boolean, failed?: string[]) => void
}) {
  const { t } = useTranslation([
    'appRows',
    'appBulkScale',
    'appBulkResources',
    'appPendingFleet',
  ])
  const queryClient = useQueryClient()
  const inputId = useId()
  const scaleFields = useMemo(() => valueFields(action, value), [action, value])
  const [plan, setPlan] = useState<BulkResponse | null>(null)
  const [applied, setApplied] = useState<BulkResponse | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [typed, setTyped] = useState('')
  const [running, setRunning] = useState(false)
  const [force, setForce] = useState(false)
  const [pause, setPause] = useState('')
  const pauseSeconds = Math.floor(Number(pause)) || 0
  const forceable = action === 'restart' || action === 'stop'

  useEffect(() => {
    let live = true
    postBulk({
      action,
      names,
      value: value || undefined,
      ...scaleFields,
      dry_run: true,
      force,
    })
      .then((res) => {
        if (live) setPlan(res)
      })
      .catch((err: unknown) => {
        if (live) setError(err instanceof Error ? err.message : String(err))
      })
    return () => {
      live = false
    }
  }, [action, names, value, scaleFields, force])

  const targets = (plan?.results ?? [])
    .filter((r) => r.status === 'would_apply')
    .map((r) => r.name)
  const label = isOwnAction(action)
    ? t(ownLabelKey(action))
    : t(`bulkBar.action.${action}`)
  const confirmed = typed.trim() === String(targets.length)

  const apply = async () => {
    setRunning(true)
    setError(null)
    try {
      const res = await postBulk({
        action,
        names: targets,
        value: value || undefined,
        ...scaleFields,
        confirm_count: targets.length,
        confirm_names: action === 'delete' ? targets : undefined,
        force,
        // A pause only happens between waves, so restart one app at a time.
        ...(action === 'restart' && pauseSeconds > 0
          ? { batch_size: 1, pause_seconds: pauseSeconds }
          : {}),
      })
      setApplied(res)
      void queryClient.invalidateQueries({ queryKey: appKeys.all })
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setRunning(false)
    }
  }

  const failedNames = (applied?.results ?? [])
    .filter((r) => r.status !== 'ok')
    .map((r) => r.name)
  const failed = failedNames.length

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !running) onClose(applied !== null, failedNames)
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {applied
              ? t('bulkBar.resultsTitle', { action: label })
              : t('bulkBar.reviewTitle', {
                  action: label,
                  count: names.length,
                })}
          </DialogTitle>
          <DialogDescription>
            {applied
              ? t('bulkBar.summary', {
                  ok: applied.results.length - failed,
                  failed,
                })
              : t('bulkBar.reviewDescription')}
          </DialogDescription>
        </ModalHeader>
        {applied ? (
          <ResultList results={applied.results} />
        ) : plan ? (
          <>
            <ResultList results={plan.results} />
            {DISRUPTIVE.has(action) && targets.length > 0 ? (
              <p className="flex items-start gap-1.5 text-sm text-foreground">
                <TriangleAlertGlassIcon
                  className="mt-0.5 size-5 shrink-0 text-tone-warning"
                  aria-hidden="true"
                />
                {action === 'rollback'
                  ? t('appBulkScale:warning.rollback', {
                      count: targets.length,
                    })
                  : t(
                      `bulkBar.warning.${action === 'delete' ? 'delete' : 'stop'}`,
                      {
                        count: targets.length,
                      },
                    )}
              </p>
            ) : null}
            {targets.length > 0 ? (
              <div className="flex flex-col gap-1">
                <label htmlFor={inputId} className="text-sm">
                  {t('bulkBar.typeCount', { count: targets.length })}
                </label>
                <Input
                  id={inputId}
                  inputMode="numeric"
                  autoComplete="off"
                  value={typed}
                  className="h-8 w-24"
                  onChange={(e) => {
                    setTyped(e.target.value)
                  }}
                />
              </div>
            ) : null}
          </>
        ) : error ? null : (
          <p className="text-sm text-muted-foreground" role="status">
            {t('bulkBar.checking')}
          </p>
        )}
        {action === 'restart' && !applied ? (
          <label className="flex flex-wrap items-center gap-2 text-sm">
            {t('bulkBar.pause')}
            <Input
              type="number"
              min={0}
              inputMode="numeric"
              value={pause}
              disabled={running}
              className="h-8 w-24"
              onChange={(e) => {
                setPause(e.target.value)
              }}
            />
            <span className="w-full text-xs text-muted-foreground">
              {t('bulkBar.pauseHint')}
            </span>
          </label>
        ) : null}
        {forceable && !applied ? (
          <label className="flex items-start gap-2 text-sm">
            <Checkbox
              checked={force}
              disabled={running}
              onCheckedChange={(next) => {
                setPlan(null)
                setTyped('')
                setForce(next)
              }}
            />
            {t('bulkBar.force')}
          </label>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={running}
            onClick={() => {
              onClose(applied !== null, failedNames)
            }}
          >
            {applied
              ? failed > 0
                ? t('bulkBar.keepFailed', { count: failed })
                : t('bulkBar.close')
              : t('bulkBar.cancel')}
          </Button>
          {applied ? null : (
            <Button
              type="button"
              variant={DISRUPTIVE.has(action) ? 'destructive' : 'default'}
              disabled={targets.length === 0 || !confirmed || running}
              onClick={() => {
                void apply()
              }}
            >
              {running
                ? t('bulkBar.working')
                : t('bulkBar.confirm', {
                    action: label,
                    count: targets.length,
                  })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

/** BulkActionsBar runs restart, redeploy, stop and the other bulk verbs on the selected apps. */
export function BulkActionsBar({
  selected,
  canAct,
  onClear,
  onKeep,
}: {
  selected: string[]
  canAct: boolean
  onClear: () => void
  // Leaves the apps an action failed on selected, ready for another try.
  onKeep?: (names: string[]) => void
}) {
  const { t } = useTranslation([
    'appRows',
    'appBulkScale',
    'appBulkResources',
    'appPendingFleet',
  ])
  const [pending, setPending] = useState<BulkAction | null>(null)
  const [copying, setCopying] = useState(false)
  const [more, setMore] = useState<BulkAction | ''>('')
  const [value, setValue] = useState('')
  const count = selected.length
  useEffect(() => {
    if (count === 0 || pending || copying) return
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (e.key !== 'Escape' || e.defaultPrevented) return
      if (el.closest('input, textarea, select, [role="dialog"]')) return
      if (document.querySelector('[role="dialog"], [role="menu"]')) return
      onClear()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [count, pending, copying, onClear])
  const moreSpec = MORE.find((m) => m.value === more)
  const valueLabel = moreSpec?.needsValue
    ? isResourceAction(moreSpec.value)
      ? t(`appBulkResources:value.${moreSpec.value}`)
      : moreSpec.value === 'scale'
        ? t('appBulkScale:value.scale')
        : t(`bulkBar.value.${moreSpec.value as ValueAction}`)
    : ''

  return (
    <>
      <p role="status" aria-live="polite" className="sr-only">
        {count > 0 ? t('bulkBar.selected', { count }) : ''}
      </p>
      {count > 0 ? (
        <div
          role="region"
          aria-label={t('bulkBar.region')}
          data-dock-avoid=""
          className="fixed bottom-[calc(4.5rem+env(safe-area-inset-bottom))] md:bottom-[max(1.5rem,env(safe-area-inset-bottom))] left-1/2 z-30 flex w-max max-w-[calc(100vw-1rem)] -translate-x-1/2 flex-wrap items-center justify-center gap-2 max-sm:w-[calc(100vw-1rem)] max-sm:flex-nowrap max-sm:justify-start max-sm:overflow-x-auto max-sm:[&>*]:shrink-0 glass glass-thick rounded-xl px-3 py-2"
        >
          <span className="text-sm font-medium" aria-hidden="true">
            {t('bulkBar.selected', { count })}
          </span>
          {PRIMARY.map(({ value: v, icon: Icon }) => (
            <Button
              key={v}
              type="button"
              size="sm"
              variant={v === 'stop' ? 'outline' : 'default'}
              disabled={!canAct}
              onClick={() => {
                setValue('')
                setPending(v)
              }}
            >
              <Icon size="1.4em" aria-hidden="true" />
              {t(`bulkBar.action.${v}`)}
            </Button>
          ))}
          <SleepBulkActions
            apps={selected}
            disabled={!canAct}
            onApplied={onClear}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!canAct}
            onClick={() => {
              setCopying(true)
            }}
          >
            {t('copySettings.open')}
          </Button>
          <NativeSelect
            aria-label={t('bulkBar.more')}
            value={more}
            disabled={!canAct}

            onChange={(e) => {
              setMore(e.target.value as BulkAction | '')
              setValue('')
            }}
          >
            <option value="">{t('bulkBar.more')}</option>
            {MORE.map((m) => (
              <option key={m.value} value={m.value}>
                {isOwnAction(m.value)
                  ? t(ownLabelKey(m.value))
                  : t(`bulkBar.action.${m.value}`)}
              </option>
            ))}
          </NativeSelect>
          {moreSpec?.needsValue ? (
            <Input
              value={value}
              aria-label={valueLabel}
              placeholder={valueLabel}
              title={
                isResourceAction(moreSpec.value)
                  ? t(`appBulkResources:hint.${moreSpec.value}`)
                  : moreSpec.value === 'scale'
                    ? t('appBulkScale:hint.scale')
                    : undefined
              }
              className="h-8 w-full sm:w-44"
              onChange={(e) => {
                setValue(e.target.value)
              }}
            />
          ) : null}
          {more ? (
            <Button
              type="button"
              size="sm"
              variant={more === 'delete' ? 'destructive' : 'outline'}
              disabled={
                !canAct ||
                (moreSpec?.needsValue &&
                  (more === 'scale' || isResourceAction(more)
                    ? Object.keys(valueFields(more, value)).length === 0
                    : !value.trim()))
              }
              onClick={() => {
                setPending(more)
              }}
            >
              {t('bulkBar.review')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t('bulkBar.clear')}
            onClick={onClear}
          >
            <XGlassIcon size="1.4em" />
          </Button>
          {canAct ? null : (
            <p className="w-full text-center text-xs text-muted-foreground">
              {t('bulkBar.readOnly')}
            </p>
          )}
        </div>
      ) : null}
      {pending ? (
        <BulkDialog
          action={pending}
          value={value.trim()}
          names={selected}
          onClose={(applied, failed = []) => {
            setPending(null)
            if (!applied) return
            setMore('')
            if (onKeep && failed.length > 0) onKeep(failed)
            else onClear()
          }}
        />
      ) : null}
      {copying ? (
        <Suspense fallback={null}>
          <CopySettingsDialog
            names={selected}
            onClose={(applied, notCopied = []) => {
              setCopying(false)
              if (!applied) return
              if (onKeep && notCopied.length > 0) onKeep(notCopied)
              else onClear()
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
