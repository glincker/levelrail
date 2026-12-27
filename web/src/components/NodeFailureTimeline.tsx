import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Skeleton } from '@/components/ui/skeleton'
import { useNodeFailureTimeline } from '../queries/nodeFailure'
import { formatAbsoluteTime, formatRelativeTime } from '../lib/relativeTime'
import { LoadError } from './LoadError'
import type { NodeFailureTimelineEvent } from '../types/nodeFailure'

const DOT: Record<string, string> = {
  unreachable: 'bg-amber-500',
  lost: 'bg-red-600 dark:bg-red-400',
  recovering: 'bg-sky-500',
  resolved: 'bg-green-600 dark:bg-green-400',
  move: 'bg-green-600 dark:bg-green-400',
  fence: 'bg-sky-500',
  wait: 'bg-muted-foreground',
  restore: 'bg-sky-500',
  fail: 'bg-red-600 dark:bg-red-400',
}

// Recent steps shown in the card; the server caps what a client may ask for.
const VISIBLE_STEPS = 20

type StepKey =
  | 'unreachable'
  | 'recovering'
  | 'resolved'
  | 'lost'
  | 'move'
  | 'fail'
  | 'fence'
  | 'wait'
  | 'restore'

const STEP_KEYS: readonly string[] = [
  'unreachable',
  'recovering',
  'resolved',
  'lost',
  'move',
  'fail',
  'fence',
  'wait',
  'restore',
]

function isStepKey(k: string): k is StepKey {
  return STEP_KEYS.includes(k)
}

function stepKey(e: NodeFailureTimelineEvent): StepKey {
  const k = e.phase ?? e.action ?? 'unreachable'
  return isStepKey(k) ? k : 'unreachable'
}

// Vertical history of one failing node, newest step first, read from the audit log.
export function NodeFailureTimeline({ nodeId }: { nodeId: string }) {
  // Own namespace keeps the large nodes locale chunk from growing.
  const t = useUntypedNamespaceT('nodeFailures')
  const timeline = useNodeFailureTimeline(nodeId, VISIBLE_STEPS)

  return (
    <section className="space-y-2" aria-label={t('timeline.title')}>
      <h3 className="text-sm font-medium text-foreground">
        {t('timeline.title')}
      </h3>
      {timeline.isPending ? (
        <Skeleton className="h-10 w-full" />
      ) : timeline.isError ? (
        <LoadError
          title={t('timeline.loadFailed')}
          error={timeline.error}
          onRetry={() => void timeline.refetch()}
        />
      ) : timeline.data.events.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('timeline.empty')}</p>
      ) : (
        <ol className="space-y-3 border-l border-border pl-4">
          {timeline.data.events.map((e) => {
            const key = stepKey(e)
            return (
              <li
                key={`${e.at}-${key}-${e.name ?? ''}`}
                className="relative space-y-0.5"
              >
                <span
                  aria-hidden="true"
                  className={`absolute -left-[1.3125rem] top-1.5 size-2 rounded-full ${DOT[key] ?? 'bg-muted-foreground'}`}
                />
                <p className="text-sm text-foreground">
                  {t(`timeline.step.${key}`, {
                    name: e.name ?? '',
                    target: e.target ?? '?',
                  })}
                </p>
                {e.reason ? (
                  <p className="text-xs text-muted-foreground">{e.reason}</p>
                ) : null}
                <time
                  dateTime={e.at}
                  title={formatAbsoluteTime(e.at)}
                  className="text-xs text-muted-foreground"
                >
                  {formatRelativeTime(e.at)}
                </time>
              </li>
            )
          })}
        </ol>
      )}
    </section>
  )
}

// ref: 2fffdf292c7e
