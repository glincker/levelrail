import { useEffect, useId, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Progress, ProgressLabel } from '@/components/ui/progress'
import {
  DatabaseSwitchError,
  findUnrestarted,
  planDatabaseSwitch,
  runDatabaseSwitch,
  type Blocked,
  type LinkRef,
  type SwitchAppResult,
  type SwitchPlan,
  type SwitchResult,
} from '../../lib/databaseSwitch'
import { appKeys } from '../../queries/apps'
import { databaseKeys } from '../../queries/databases'

interface Direction {
  from: string
  to: string
  /** Set when going back: exactly the links that were moved. */
  only?: LinkRef[]
  /** Makes a retry of the same links read the plan again. */
  attempt?: number
}

const DONE = ['moved', 'unverified', 'failed']

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

/** Links of `only` that a go back did not put back yet. */
function linksLeft(
  only: LinkRef[] | undefined,
  result: SwitchResult | undefined,
): LinkRef[] {
  if (!only) return []
  const same = (a: LinkRef, b: LinkRef) =>
    a.app === b.app && a.envVar === b.envVar
  const back = [
    ...(result?.moved ?? []),
    // A failed app can still end up where it should go.
    ...(result?.apps ?? []).flatMap((a) =>
      (a.observed ?? [])
        .filter((o) => o.on === 'to')
        .map((o) => ({ app: a.app, envVar: o.envVar })),
    ),
  ]
  return only.filter((l) => !back.some((b) => same(b, l)))
}

/** Moves the apps of one database to another: plan, typed confirm, one app at a time. */
export function DatabaseSwitchDialog({
  from,
  to,
  onClose,
}: {
  from: string
  to: string
  onClose: () => void
}) {
  const { t } = useTranslation(['databases', 'databaseSwitch'])
  const queryClient = useQueryClient()
  const [direction, setDirection] = useState<Direction>({ from, to })
  const [typed, setTyped] = useState('')
  const [progress, setProgress] = useState<SwitchAppResult[]>()
  const confirmId = useId()
  // Without this window nobody sees the result, so no further app may start.
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  const plan = useQuery({
    queryKey: ['database-switch', direction],
    queryFn: () =>
      planDatabaseSwitch(direction.from, direction.to, direction.only),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const unrestarted = useQuery({
    queryKey: ['database-switch-unrestarted', direction.to],
    queryFn: () => findUnrestarted(direction.to),
    gcTime: 0,
    retry: false,
  })

  const change = useMutation({
    meta: { errorToast: false },
    mutationFn: (confirmed: SwitchPlan) =>
      runDatabaseSwitch(
        confirmed,
        direction.only,
        setProgress,
        () => gone.current,
      ),
    onError: (err) => {
      if (err instanceof DatabaseSwitchError && err.reason === 'changed') {
        setTyped('')
        void plan.refetch()
      }
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
      void queryClient.invalidateQueries({ queryKey: appKeys.all })
    },
  })

  const busy = change.isPending
  useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: false,
  })
  // Leaving halfway would skip the steps that put an app back.
  useEffect(() => {
    if (!busy) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [busy])

  function blockedText(b: Blocked): string {
    return t(`databaseSwitch:blocked.${b.code}`, { detail: b.detail })
  }

  function message(err: unknown): string {
    if (!(err instanceof DatabaseSwitchError)) {
      return err instanceof Error ? err.message : ''
    }
    const { cause, blocked, ...details } = err.details
    return t(`databaseSwitch:error.${err.reason}`, {
      from: direction.from,
      to: direction.to,
      ...details,
      detail: blocked ? blockedText(blocked) : message(cause),
    }).trim()
  }

  function startOver(next: Direction) {
    change.reset()
    setProgress(undefined)
    setTyped('')
    setDirection(next)
  }

  const p = plan.data
  const ran = busy || change.isSuccess
  const movable = p?.apps.filter((a) => !a.blocked).length ?? 0
  const rows = progress ?? []
  const total = rows.filter((r) => r.state !== 'blocked').length
  const done = rows.filter((r) => DONE.includes(r.state)).length
  const moved = change.data?.moved ?? []
  const left = linksLeft(direction.only, change.data)
  const canRetry = left.length > 0 && (ran ? !busy : plan.isError)
  const canGoBack = moved.length > 0 && left.length === 0
  const failure = change.error ?? plan.error
  const names = { from: direction.from, to: direction.to }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose()
      }}
      size="md"
      title={t(
        direction.only ? 'databaseSwitch:backTitle' : 'databaseSwitch:title',
      )}
      subtitle={t('databaseSwitch:subtitle', names)}
      keepOpenOnOutsidePress
    >
      <div className="space-y-3 text-sm">
        {plan.isFetching && !ran ? (
          <p className="text-muted-foreground" role="status">
            {t('databaseSwitch:checking')}
          </p>
        ) : null}

        {!ran && unrestarted.data?.length ? (
          <div role="alert" className="text-tone-warning">
            <p>{t('databaseSwitch:unrestarted', { to: direction.to })}</p>
            <ul className="list-disc pl-5">
              {unrestarted.data.map((app) => (
                <li key={app}>
                  <Link
                    to="/apps/$name"
                    params={{ name: app }}
                    className="underline underline-offset-2"
                  >
                    {app}
                  </Link>
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {!ran && unrestarted.error ? (
          <p className="text-tone-warning">
            {t('databaseSwitch:unrestartedUnknown')}
          </p>
        ) : null}

        {p && !ran ? (
          p.apps.length === 0 ? (
            <p className="text-muted-foreground">
              {t('databaseSwitch:none', { from: direction.from })}
            </p>
          ) : (
            <>
              <ul
                className="space-y-2"
                aria-label={t('databaseSwitch:planLabel')}
              >
                {p.apps.map((a) => (
                  <li key={a.app}>
                    <p className="font-medium text-foreground">{a.app}</p>
                    {a.blocked ? (
                      <p className="text-tone-warning">
                        {t('databaseSwitch:notMoved', {
                          reason: blockedText(a.blocked),
                        })}
                      </p>
                    ) : (
                      <ul className="font-mono break-all text-muted-foreground">
                        {a.links.map((l) => (
                          <li key={`${l.envVar}:${l.field}`}>
                            {l.envVar} ({l.field})
                          </li>
                        ))}
                      </ul>
                    )}
                  </li>
                ))}
              </ul>
              <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
                <li>{t('databaseSwitch:oneAtATime')}</li>
                <li>{t('databaseSwitch:lost', names)}</li>
                <li>{t('databaseSwitch:kept', names)}</li>
                <li>{t('databaseSwitch:appYaml', names)}</li>
                <li>{t('databaseSwitch:hidden')}</li>
              </ul>
              {p.warnings.map((w) => (
                <p key={w} className="text-tone-warning">
                  {t(`databaseSwitch:warning.${w}`, {
                    ...names,
                    engine: p.from.engine,
                    fromVersion: p.from.version,
                    toVersion: p.to.version,
                  })}
                </p>
              ))}
              {movable > 0 ? (
                <div className="space-y-1">
                  <label htmlFor={confirmId} className="text-foreground">
                    {t('databaseSwitch:typeName', { to: direction.to })}
                  </label>
                  <Input
                    id={confirmId}
                    value={typed}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) => {
                      setTyped(e.target.value)
                    }}
                  />
                </div>
              ) : (
                <p className="text-destructive">
                  {t('databaseSwitch:noneMovable')}
                </p>
              )}
            </>
          )
        ) : null}

        {ran ? (
          <>
            {busy ? (
              <p className="text-muted-foreground">
                {t('databaseSwitch:keepOpen')}
              </p>
            ) : null}
            <Progress value={total ? (done / total) * 100 : null}>
              <ProgressLabel>
                {t('databaseSwitch:progress', { done, total })}
              </ProgressLabel>
            </Progress>
            <ul className="space-y-2" aria-live="polite">
              {rows.map((r) => (
                <li key={r.app}>
                  <p>
                    <span className="font-medium text-foreground">{r.app}</span>
                    {': '}
                    <span
                      className={
                        r.state === 'failed'
                          ? 'text-destructive'
                          : 'text-muted-foreground'
                      }
                    >
                      {t(`databaseSwitch:state.${r.state}`)}
                    </span>
                  </p>
                  {r.blocked ? (
                    <p className="text-muted-foreground">
                      {blockedText(r.blocked)}
                    </p>
                  ) : null}
                  {r.state === 'unverified' ? (
                    <p className="text-tone-warning">
                      {t('databaseSwitch:unverified')}
                    </p>
                  ) : null}
                  {r.error ? (
                    <p role="alert" className="text-destructive">
                      {message(r.error)}
                    </p>
                  ) : null}
                  {r.undo ? (
                    <p className="text-tone-warning">
                      {t(`databaseSwitch:undo.${r.undo}`, names)}
                    </p>
                  ) : null}
                  {r.observed ? (
                    <ul className="font-mono break-all text-muted-foreground">
                      {r.observed.map((o) => (
                        <li key={o.envVar}>
                          {t(`databaseSwitch:observed.${o.on}`, {
                            ...names,
                            envVar: o.envVar,
                          })}
                        </li>
                      ))}
                    </ul>
                  ) : null}
                </li>
              ))}
            </ul>
            {canGoBack ? (
              <p className="text-muted-foreground">
                {t('databaseSwitch:goBackNote', names)}
              </p>
            ) : null}
          </>
        ) : null}

        {failure ? (
          <p role="alert" className="text-destructive">
            {message(failure)}
          </p>
        ) : null}
      </div>

      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={onClose}
        >
          {t('databaseSwitch:close')}
        </Button>
        {canGoBack ? (
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              startOver({
                from: direction.to,
                to: direction.from,
                only: moved,
              })
            }}
          >
            {t('databaseSwitch:goBack')}
          </Button>
        ) : null}
        {canRetry ? (
          <Button
            type="button"
            variant="outline"
            disabled={plan.isFetching}
            onClick={() => {
              startOver({
                ...direction,
                only: left,
                attempt: (direction.attempt ?? 0) + 1,
              })
            }}
          >
            {t('databaseSwitch:tryLeft')}
          </Button>
        ) : null}
        {!ran && movable > 0 ? (
          <Button
            type="button"
            disabled={plan.isFetching || typed !== direction.to}
            onClick={() => {
              if (p) change.mutate(p)
            }}
          >
            {t('databaseSwitch:confirm')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 54be229273c6
