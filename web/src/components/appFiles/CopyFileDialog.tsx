import { LoadError } from '@/components/LoadError'
import { useEffect, useId, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  copyToApps,
  isCopyable,
  planState,
  planTargets,
  type CopyResult,
  type PlanState,
  type SourceFile,
  type TargetPlan,
} from '../../lib/copyAppFile'
import { appFilesKeys, type AppFile } from '../../queries/appFiles'
import { appKeys, fetchApps } from '../../queries/apps'
import type { AppListEntry } from '../../types/appDetail'

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

const byteSize = (text: string) => new TextEncoder().encode(text).length

const BAD_STATES = new Set([
  'refused',
  'unclear',
  'changed',
  'secret',
  'unread',
])

export function CopyFileDialog({
  appName,
  file,
  onClose,
}: {
  appName: string
  file: AppFile
  onClose: () => void
}) {
  const { t } = useTranslation('appFiles')
  const id = useId()
  const queryClient = useQueryClient()
  // Taken once, so the text on screen is the text that gets written.
  const [source] = useState<SourceFile>(() => ({
    path: file.path,
    mode: file.mode,
    content: file.content ?? '',
  }))
  const allowed = isCopyable(file)
  const [filter, setFilter] = useState('')
  const [chosen, setChosen] = useState<Set<string>>(new Set())
  const [plans, setPlans] = useState<TargetPlan[] | null>(null)
  const [ticks, setTicks] = useState<Record<string, boolean>>({})
  const [copyMode, setCopyMode] = useState(false)
  const [restart, setRestart] = useState(false)
  const [results, setResults] = useState<CopyResult[] | null>(null)
  const [busy, setBusy] = useState<'compare' | 'copy' | null>(null)
  const [confirmClose, setConfirmClose] = useState(false)
  // Leaving or closing stops the requests that were not sent yet.
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const list = useQuery({
    queryKey: appKeys.list(),
    queryFn: () => fetchApps(),
    enabled: allowed,
    retry: false,
  })
  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: busy !== 'copy',
    enableBeforeUnload: () => busy === 'copy',
    withResolver: true,
  })

  const others = (list.data ?? []).filter((a) => a.name !== appName)
  const shown = others.filter((a) =>
    a.name.toLowerCase().includes(filter.trim().toLowerCase()),
  )
  const entry = new Map<string, AppListEntry>(others.map((a) => [a.name, a]))
  const rows = (plans ?? []).map((plan) => {
    const state = planState(plan, source, copyMode)
    const writable = state === 'new' || state === 'different'
    return {
      plan,
      state,
      writable,
      ticked: writable && (ticks[plan.app] ?? state === 'new'),
    }
  })
  const targets = rows.flatMap((r) =>
    r.ticked && r.plan.seen !== undefined
      ? [{ app: r.plan.app, seen: r.plan.seen }]
      : [],
  )

  function choose(name: string, on: boolean) {
    const next = new Set(chosen)
    if (on) next.add(name)
    else next.delete(name)
    setChosen(next)
  }

  async function compare() {
    setBusy('compare')
    const read = await planTargets(
      others.filter((a) => chosen.has(a.name)).map((a) => a.name),
      source.path,
      () => alive.current,
    )
    if (!alive.current) return
    setTicks({})
    setPlans(read)
    setBusy(null)
  }

  async function copy() {
    setBusy('copy')
    setConfirmClose(false)
    await copyToApps(
      source,
      targets,
      { copyMode, restart },
      setResults,
      () => alive.current,
    )
    for (const { app } of targets) {
      void queryClient.invalidateQueries({ queryKey: appFilesKeys.list(app) })
    }
    void queryClient.invalidateQueries({ queryKey: appKeys.all })
    if (alive.current) setBusy(null)
  }

  function close() {
    if (busy === 'copy') setConfirmClose(true)
    else onClose()
  }

  function planText(state: PlanState, plan: TargetPlan) {
    if (state === 'different' && plan.seen) {
      return t('copy.plan.different', {
        theirs: byteSize(plan.seen.content),
        theirMode: plan.seen.mode,
        ours: byteSize(source.content),
      })
    }
    if (state === 'unread') {
      return t('copy.plan.unread', { message: plan.error })
    }
    return t(`copy.plan.${state}`)
  }

  function resultText(r: CopyResult) {
    const parts = [t(`copy.state.${r.state}`)]
    if (r.restart) parts.push(t(`copy.restartState.${r.restart}`))
    if (r.message) parts.push(r.message)
    return parts.join('. ')
  }

  const done = (results ?? []).filter((r) => r.state === 'copied').length

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={t('copy.title')}
        subtitle={
          <span className="font-mono break-all">
            {source.path} ({source.mode})
          </span>
        }
        focusBody
      >
        <div className="grid gap-3 text-sm">
          {!allowed ? (
            <p role="alert" className="text-destructive">
              {t('copy.secretSource')}
            </p>
          ) : results ? (
            <>
              <ul
                aria-live="polite"
                className="grid max-h-64 gap-1 overflow-y-auto"
              >
                {results.map((r) => (
                  <li key={r.app} className="break-all">
                    <span className="font-medium">{r.app}</span>{' '}
                    <span
                      className={
                        BAD_STATES.has(r.state) || r.restart === 'unhealthy'
                          ? 'text-destructive'
                          : 'text-muted-foreground'
                      }
                    >
                      {resultText(r)}
                    </span>
                  </li>
                ))}
              </ul>
              <p role="status" className="font-medium">
                {busy ? t('copy.keepOpen') : t('copy.summary', { count: done })}
              </p>
            </>
          ) : (
            <>
              <pre
                tabIndex={0}
                aria-label={t('copy.text')}
                className="max-h-32 overflow-auto rounded-lg border bg-muted p-2 font-mono text-xs"
              >
                {source.content}
              </pre>
              <p className="text-muted-foreground">{t('copy.textHint')}</p>
              {plans ? (
                <>
                  <ul className="grid max-h-64 gap-2 overflow-y-auto">
                    {rows.map(({ plan, state, writable, ticked }) => {
                      const app = entry.get(plan.app)
                      return (
                        <li key={plan.app} className="flex items-start gap-2">
                          <Checkbox
                            className="mt-0.5"
                            aria-label={plan.app}
                            aria-describedby={`${id}-${plan.app}`}
                            checked={ticked}
                            disabled={!writable}
                            onCheckedChange={(on) =>
                              setTicks({ ...ticks, [plan.app]: on === true })
                            }
                          />
                          <span
                            id={`${id}-${plan.app}`}
                            className="grid min-w-0 gap-0.5 break-all"
                          >
                            <span className="font-medium">{plan.app}</span>
                            <span className="text-xs text-muted-foreground">
                              {planText(state, plan)}
                            </span>
                            {writable && app?.managed_by_stack ? (
                              <span className="text-xs text-warning">
                                {t('copy.stack', {
                                  stack: app.managed_by_stack,
                                })}
                              </span>
                            ) : null}
                            {writable && restart && app?.env_dirty ? (
                              <span className="text-xs text-warning">
                                {t('copy.pending')}
                              </span>
                            ) : null}
                          </span>
                        </li>
                      )
                    })}
                  </ul>
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id={`${id}-mode`}
                      checked={copyMode}
                      onCheckedChange={(v) => setCopyMode(v === true)}
                    />
                    <Label htmlFor={`${id}-mode`}>
                      {t('copy.copyMode', { mode: source.mode })}
                    </Label>
                  </div>
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id={`${id}-restart`}
                      checked={restart}
                      onCheckedChange={(v) => setRestart(v === true)}
                    />
                    <Label htmlFor={`${id}-restart`}>{t('copy.restart')}</Label>
                  </div>
                  <p className="text-muted-foreground">
                    {t(restart ? 'copy.restartNote' : 'copy.noRestartNote')}
                  </p>
                  <p className="text-muted-foreground">{t('copy.specNote')}</p>
                </>
              ) : list.isPending ? (
                <p role="status" className="text-muted-foreground">
                  {t('copy.loading')}
                </p>
              ) : list.isError ? (
                <LoadError
                  title={t('copy.listFailed', { message: list.error.message })}
                  error={list.error}
                  onRetry={() => void list.refetch()}
                />
              ) : others.length === 0 ? (
                <p>{t('copy.noApps')}</p>
              ) : (
                <fieldset className="grid gap-2" disabled={busy !== null}>
                  <legend className="mb-2 font-medium">{t('copy.apps')}</legend>
                  <Input
                    type="search"
                    aria-label={t('copy.filter')}
                    placeholder={t('copy.filter')}
                    value={filter}
                    onChange={(e) => setFilter(e.target.value)}
                  />
                  <ul className="grid max-h-48 gap-1 overflow-y-auto">
                    {shown.map((app) => (
                      <li key={app.name} className="flex items-center gap-2">
                        <Checkbox
                          aria-label={app.name}
                          checked={chosen.has(app.name)}
                          onCheckedChange={(on) =>
                            choose(app.name, on === true)
                          }
                        />
                        <span className="min-w-0 break-all">{app.name}</span>
                      </li>
                    ))}
                  </ul>
                </fieldset>
              )}
              {busy === 'compare' ? (
                <p role="status" className="text-muted-foreground">
                  {t('copy.comparing')}
                </p>
              ) : null}
            </>
          )}
          <ModalFooter>
            {plans && !results ? (
              <Button
                type="button"
                variant="ghost"
                onClick={() => setPlans(null)}
              >
                {t('copy.back')}
              </Button>
            ) : null}
            <Button type="button" variant="outline" onClick={close}>
              {t(results || !allowed ? 'copy.close' : 'dialog.cancel')}
            </Button>
            {!allowed || results ? null : plans ? (
              <Button
                type="button"
                disabled={busy !== null || targets.length === 0}
                onClick={() => {
                  void copy()
                }}
              >
                {t('copy.action', { count: targets.length })}
              </Button>
            ) : (
              <Button
                type="button"
                disabled={busy !== null || chosen.size === 0}
                onClick={() => {
                  void compare()
                }}
              >
                {t('copy.compare')}
              </Button>
            )}
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={blocker.status === 'blocked' || (confirmClose && busy === 'copy')}
        onOpenChange={(open) => {
          if (open) return
          setConfirmClose(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('copy.leaveTitle')}
        description={t('copy.leaveBody')}
        confirmLabel={t('copy.leave')}
        cancelLabel={t('copy.stay')}
        onConfirm={() => {
          alive.current = false
          onClose()
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: 5f1ebbac93b6
