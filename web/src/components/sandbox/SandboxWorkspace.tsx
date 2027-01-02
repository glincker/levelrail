import { lazy, Suspense, useEffect, useEffectEvent, useState } from 'react'
import {
  ChevronDownGlassIcon,
  ClockGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatDateTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  boxCapacity,
  isChangingState,
  needsCard,
  useBoxExec,
  useCreateBox,
  useDeleteBox,
  useInstaboxBoxes,
  useInstaboxPlan,
  type InstaboxBox,
} from '../../queries/instabox'
import {
  lifetime,
  lifetimeLabel,
  nextDeletion,
  snapshotDue,
} from './boxLifetime'
import { EXEC_TIMEOUT_SECONDS, TTL_SECONDS, TTLS, type Ttl } from './boxOptions'
import { NEW_BOX, TargetList, TargetPicker } from './BoxTargets'
import { BoxStateBadge } from './SandboxBadge'
import { BoxActions } from './BoxActions'
import { CardRequired } from './CardRequired'
import { DeleteBoxDialog } from './DeleteBoxDialog'
import { PortList } from './PortList'
import { SnapshotList } from './SnapshotList'
import { toLine, type ShellEntry } from './shellText'
import { TemplateSelect } from './TemplateSelect'
import { useTemplateChoice } from './useTemplateChoice'

const BoxShell = lazy(() => import('./BoxShell'))
const OpenPortDialog = lazy(() => import('./OpenPortDialog'))

const COUNTDOWN_TICK_MS = 30_000

// Examples only fill the prompt. The user still presses Run.
const EXAMPLES = [
  {
    id: 'script',
    icon: TerminalGlassIcon,
    command: 'curl -fsSL https://get.docker.com | sh -s -- --dry-run',
  },
  {
    id: 'machine',
    icon: ServerGlassIcon,
    command: 'cat /etc/os-release; nproc; df -h',
  },
  {
    id: 'site',
    icon: GlobeGlassIcon,
    command: 'curl -sSI https://example.com',
  },
] as const

function useNow(): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, COUNTDOWN_TICK_MS)
    return () => {
      window.clearInterval(id)
    }
  }, [])
  return now
}

function Examples({
  disabled,
  onPick,
}: {
  disabled: boolean
  onPick: (command: string) => void
}) {
  const t = useUntypedNamespaceT('instabox')
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button type="button" size="sm" variant="outline" disabled={disabled}>
            {t('runner.examples')}
            <ChevronDownGlassIcon aria-hidden="true" />
          </Button>
        }
      />
      <DropdownMenuContent className="w-80 max-w-[calc(100vw-2rem)]">
        {EXAMPLES.map(({ id, icon: Icon, command }) => (
          <DropdownMenuItem
            key={id}
            className="items-start gap-3 py-2"
            onClick={() => {
              onPick(command)
            }}
          >
            <Icon
              aria-hidden="true"
              className="mt-0.5 size-5 shrink-0 text-tone-accent"
            />
            <span className="min-w-0">
              <span className="block text-sm">{t(`runner.example.${id}`)}</span>
              <span className="block font-mono text-xs break-all text-muted-foreground">
                {command}
              </span>
            </span>
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

interface Target {
  id: string
  name: string
}

/**
 * One terminal with an explicit target: a new box, or one that exists. Drafts
 * and output are kept per target until the page is left.
 */
export function SandboxWorkspace({
  account,
  defaultCommand,
}: {
  account: string
  defaultCommand: string
}) {
  const t = useUntypedNamespaceT('instabox')
  const canWrite = useCanDeploy()
  const now = useNow()
  const list = useInstaboxBoxes(account)
  const plan = useInstaboxPlan(account)
  const create = useCreateBox(account)
  const exec = useBoxExec(account)
  const remove = useDeleteBox(account)
  const template = useTemplateChoice(account)
  const [target, setTarget] = useState<Target>({ id: NEW_BOX, name: '' })
  const [ttl, setTtl] = useState<Ttl>('30m')
  const [drafts, setDrafts] = useState<Record<string, string>>(() => ({
    [NEW_BOX]: toLine(defaultCommand),
  }))
  const [output, setOutput] = useState<Record<string, ShellEntry[]>>({})
  // The box made for a command, and that command until the box is ready.
  const [made, setMade] = useState<InstaboxBox | null>(null)
  const [queued, setQueued] = useState<string | null>(null)
  const [port, setPort] = useState(false)
  const [doomed, setDoomed] = useState<InstaboxBox | null>(null)

  const boxes = list.data?.boxes ?? []
  const isNew = target.id === NEW_BOX
  const capacity = boxCapacity(plan.data, list.data)
  const cardFirst = isNew && plan.data?.card_required === true
  const find = (id: string | undefined) =>
    boxes.find((b) => b.id === id) ?? (made?.id === id ? made : null)
  const live = find(target.id)
  const life = live ? lifetime(live, now) : null
  const ended =
    !isNew &&
    list.data !== undefined &&
    (live === null || live.state === 'deleted' || life?.minutes === 0)
  const madeLive = made ? find(made.id) : null
  const madeReady = madeLive !== null && !isChangingState(madeLive.state)
  const starting = create.isPending || queued !== null
  const settling = live !== null && isChangingState(live.state)
  // The server refuses commands in a paused box and in one made elsewhere.
  const paused = live?.state === 'paused' ? 'paused' : null
  const blocked =
    live === null || ended ? null : live.managed ? paused : 'unmanaged'
  const busy = starting || exec.isPending || settling
  const atLimit = isNew && capacity?.full === true
  const draft = drafts[target.id] ?? ''
  const entries = output[target.id] ?? []
  const last = entries.at(-1)
  const canRun =
    canWrite &&
    draft.trim() !== '' &&
    !busy &&
    !atLimit &&
    !cardFirst &&
    !ended &&
    blocked === null &&
    !(isNew && template.loading)
  const nextFree = atLimit ? nextDeletion(boxes) : null

  const setDraft = (id: string, text: string) => {
    setDrafts((all) => ({ ...all, [id]: text }))
  }

  const execute = exec.mutate
  const [runs, setRuns] = useState(0)
  const runIn = (box: string, command: string) => {
    const id = runs + 1
    setRuns(id)
    const finish = (outcome: Partial<ShellEntry>) => {
      setOutput((all) => ({
        ...all,
        [box]: (all[box] ?? []).map((entry) =>
          entry.id === id ? { ...entry, ...outcome } : entry,
        ),
      }))
    }
    setOutput((all) => ({
      ...all,
      [box]: [...(all[box] ?? []), { id, command }],
    }))
    setDraft(box, '')
    execute(
      { box, command, timeout_seconds: EXEC_TIMEOUT_SECONDS },
      {
        onSuccess: (result) => {
          finish({ result })
        },
        onError: (error) => {
          finish({ error: error.message })
        },
      },
    )
  }

  const madeId = made?.id
  const runQueued = useEffectEvent((box: string, command: string) => {
    setQueued(null)
    runIn(box, command)
  })
  useEffect(() => {
    if (!madeId || !madeReady || queued === null) return
    // A cancelled timer keeps a remounted effect from running it twice.
    const timer = window.setTimeout(() => {
      runQueued(madeId, queued)
    }, 0)
    return () => {
      window.clearTimeout(timer)
    }
  }, [madeId, madeReady, queued])

  const submit = () => {
    if (!canRun) return
    const command = draft.trim()
    if (!isNew) {
      runIn(target.id, command)
      return
    }
    create.mutate(
      {
        name: `run-${Date.now().toString(36)}`,
        ttl_seconds: TTL_SECONDS[ttl],
        ...template.request,
      },
      {
        onSuccess: (box) => {
          setMade(box)
          setQueued(command)
          setDrafts((all) => ({ ...all, [NEW_BOX]: '', [box.id]: command }))
          // Stay put if another box was chosen while this one was made.
          setTarget((cur) =>
            cur.id === NEW_BOX ? { id: box.id, name: box.name } : cur,
          )
        },
      },
    )
  }
  const choose = (id: string) => {
    setTarget({ id, name: find(id)?.name ?? '' })
  }
  const openMade = (box: InstaboxBox) => {
    setTarget({ id: box.id, name: box.name })
  }
  const closeDelete = () => {
    setDoomed(null)
    remove.reset()
  }

  const title = isNew ? t('target.new') : (live?.name ?? target.name)
  const startingHere = starting && (isNew || target.id === made?.id)
  const runningHere = exec.isPending && exec.variables.box === target.id
  const progress = startingHere
    ? t('runner.step.create')
    : runningHere
      ? t('runner.step.run')
      : ''
  const finished = last?.result
    ? last.result.timed_out
      ? t('exec.timedOut')
      : t('exec.exitCode', { code: last.result.exit_code })
    : ''

  return (
    <section
      aria-label={t('runner.title')}
      className={cn(CARD_SURFACE, '@container/work text-card-foreground')}
    >
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4 p-4 @3xl/work:grid-cols-[16rem_minmax(0,1fr)] @3xl/work:gap-0">
        <div className="min-w-0 @3xl/work:border-r @3xl/work:border-border @3xl/work:pr-4">
          <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold">
            <LayersGlassIcon
              aria-hidden="true"
              className="size-5 text-tone-accent"
            />
            {t('target.label')}
          </h2>
          {list.isError ? (
            <div role="alert" className="mb-3 space-y-2 text-sm">
              <p className="break-words text-destructive">
                {list.data
                  ? t('stale', { error: list.error.message })
                  : `${t('loadError')}. ${list.error.message}`}
              </p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void list.refetch()}
              >
                {t('retry')}
              </Button>
            </div>
          ) : null}
          {list.isPending ? (
            <div role="status" aria-label={t('loading')}>
              <TableSkeleton columnCount={1} rowCount={3} />
            </div>
          ) : (
            <>
              <div className="hidden @3xl/work:block">
                <TargetList
                  boxes={boxes}
                  target={target.id}
                  onTarget={choose}
                  now={now}
                />
              </div>
              <div className="@3xl/work:hidden">
                <TargetPicker
                  boxes={boxes}
                  target={target.id}
                  onTarget={choose}
                  gone={
                    isNew || boxes.some((b) => b.id === target.id)
                      ? null
                      : target.name
                  }
                />
              </div>
            </>
          )}
          <SnapshotList
            account={account}
            canWrite={canWrite}
            onMade={openMade}
          />
        </div>
        <div className="min-w-0 space-y-3 @3xl/work:pl-4">
          <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-4 gap-y-2">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <TerminalGlassIcon
                aria-hidden="true"
                className="size-6 shrink-0 text-tone-accent"
              />
              <h3 className="min-w-0 font-semibold break-words">{title}</h3>
              {live ? <BoxStateBadge state={live.state} /> : null}
            </div>
            {isNew ? (
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <TemplateSelect choice={template} disabled={busy} />
                <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                  <span className="text-sm text-muted-foreground">
                    {t('runner.keepFor')}
                  </span>
                  <SegmentedControl
                    aria-label={t('newBox.lifetime')}
                    value={ttl}
                    onValueChange={setTtl}
                    disabled={busy}
                    options={TTLS.map((value) => ({
                      value,
                      label: t(`newBox.ttl.${value}`),
                    }))}
                  />
                </div>
              </div>
            ) : live && !ended ? (
              <BoxActions
                key={live.id}
                account={account}
                box={live}
                canWrite={canWrite}
                busy={exec.isPending && exec.variables.box === live.id}
                expiring={snapshotDue(life, list.data?.snapshot_prompt_secs)}
                onForked={openMade}
              >
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canWrite || settling || blocked !== null}
                  onClick={() => {
                    setPort(true)
                  }}
                >
                  {t('port.title')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canWrite || create.isPending}
                  aria-label={t('delete.label', { name: live.name })}
                  onClick={() => {
                    setDoomed(live)
                  }}
                >
                  {t('delete.action')}
                </Button>
              </BoxActions>
            ) : null}
          </div>
          {cardFirst ? (
            <CardRequired
              url={plan.data?.billing_url}
              refused={needsCard(create.error)}
              retrying={plan.isFetching}
              retryLabel={t('card.check')}
              onRetry={() => void plan.refetch()}
            />
          ) : isNew && needsCard(create.error) ? (
            <CardRequired
              refused
              retrying={busy}
              retryLabel={t('card.retryRun')}
              onRetry={canRun ? submit : undefined}
            />
          ) : isNew && create.error ? (
            <p role="alert" className="text-sm text-destructive">
              {create.error.message}
            </p>
          ) : null}
          {atLimit && capacity && !cardFirst ? (
            <div
              role="status"
              className="space-y-1 rounded-inner bg-tone-warning-soft p-3 text-sm"
            >
              <p className="font-medium">
                {t('target.full', {
                  used: capacity.used,
                  limit: capacity.limit,
                })}
              </p>
              {nextFree ? (
                <p className="text-muted-foreground">
                  {t('target.nextFree', { when: formatDateTime(nextFree) })}
                </p>
              ) : null}
            </div>
          ) : null}
          {ended ? (
            <div
              role="status"
              className="flex flex-wrap items-center justify-between gap-3 rounded-inner bg-muted p-3 text-sm"
            >
              <p>{t('target.ended')}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  choose(NEW_BOX)
                }}
              >
                {t('target.useNew')}
              </Button>
            </div>
          ) : null}
          {blocked ? (
            <p role="status" className="rounded-inner bg-muted p-3 text-sm">
              {t(`target.${blocked}`)}
            </p>
          ) : null}
          <p className="text-sm text-pretty text-muted-foreground">
            {t('shell.note')}
          </p>
          <div className="overflow-hidden rounded-element border border-border bg-zinc-50 dark:bg-zinc-950">
            <div className="h-56 p-3 @3xl/work:h-72">
              <Suspense
                fallback={
                  <p className="font-mono text-sm text-muted-foreground">
                    {t('loading')}
                  </p>
                }
              >
                <BoxShell
                  key={target.id}
                  label={t('runner.command')}
                  prompt={isNew ? '' : toLine(title)}
                  value={draft}
                  entries={entries}
                  locked={busy || ended || blocked !== null || !canWrite}
                  onChange={(text) => {
                    setDraft(target.id, text)
                  }}
                  onSubmit={submit}
                />
              </Suspense>
            </div>
            <div className="flex min-h-12 flex-wrap items-center justify-between gap-3 border-t border-border bg-card px-3 py-2">
              <span className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
                {progress ? (
                  <>
                    <LevelrailLoader size="inline" decorative />
                    {progress}
                  </>
                ) : (
                  finished
                )}
              </span>
              <Button type="button" disabled={!canRun} onClick={submit}>
                <TerminalGlassIcon aria-hidden="true" />
                {startingHere || runningHere
                  ? t('exec.running')
                  : isNew
                    ? t('runner.run')
                    : t('exec.run')}
              </Button>
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <Examples
              disabled={busy || ended || blocked !== null}
              onPick={(command) => {
                setDraft(target.id, command)
              }}
            />
            {life ? (
              <span className="flex items-center gap-2 text-sm text-muted-foreground tabular-nums">
                <ClockGlassIcon aria-hidden="true" className="size-4" />
                {lifetimeLabel(life, t)}
              </span>
            ) : null}
          </div>
          <p role="status" className="sr-only">
            {progress || finished}
          </p>
          {isNew ? null : (
            <PortList
              key={target.id}
              account={account}
              box={target.id}
              canWrite={canWrite}
            />
          )}
        </div>
      </div>
      <Suspense fallback={null}>
        {port && live ? (
          <OpenPortDialog
            account={account}
            box={live.id}
            boxName={live.name}
            onClose={() => {
              setPort(false)
            }}
          />
        ) : null}
      </Suspense>
      <DeleteBoxDialog
        box={doomed}
        pending={remove.isPending}
        error={remove.error?.message}
        onClose={closeDelete}
        onConfirm={(id) => {
          remove.mutate(id, {
            onSuccess: () => {
              closeDelete()
              if (made?.id === id) {
                setMade(null)
                setQueued(null)
              }
              if (id === target.id) choose(NEW_BOX)
            },
          })
        }}
      />
    </section>
  )
}

// ref: 16bb14c2f4d0
