import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { TLS_BAR_DAYS, TLS_TONE_CLASS, tlsTone } from '../../lib/domainTls'
import type { ExpiryMark } from './domainStats'

type State = 'expired' | 'expiring' | 'ok'

// Marks closer than one bucket would sit on top of each other.
const BUCKETS = 30
const GROUP_LIST_MAX = 8
const WORST_FIRST: State[] = ['expired', 'expiring', 'ok']

function stateOf(mark: ExpiryMark): State {
  if (mark.days < 0) return 'expired'
  return mark.expiring ? 'expiring' : 'ok'
}

// Shape carries the state too, so colour is never the only signal.
function Shape({ state }: { state: State }) {
  if (state === 'expired') {
    return <rect x="-5" y="-5" width="10" height="10" />
  }
  if (state === 'expiring') return <path d="M0 -6 L6 5 L-6 5 Z" />
  return <circle r="4" />
}

const TONE: Record<State, string> = {
  expired: TLS_TONE_CLASS[tlsTone(-1)],
  expiring: TLS_TONE_CLASS[tlsTone(0)],
  ok: TLS_TONE_CLASS.ok,
}

function share(days: number): number {
  return Math.min(Math.max(days, 0), TLS_BAR_DAYS) / TLS_BAR_DAYS
}

function groupMarks(marks: readonly ExpiryMark[]): ExpiryMark[][] {
  const groups = new Map<number, ExpiryMark[]>()
  for (const mark of marks) {
    const bucket = Math.min(Math.floor(share(mark.days) * BUCKETS), BUCKETS - 1)
    const group = groups.get(bucket)
    if (group) group.push(mark)
    else groups.set(bucket, [mark])
  }
  return [...groups.values()]
}

const HIT =
  'fill-transparent group-focus-visible:stroke-ring group-focus-visible:stroke-2'

function useMarkLabel() {
  const { t } = useTranslation('domains')
  return (mark: ExpiryMark) =>
    t(`expiry.mark.${stateOf(mark)}`, {
      domain: mark.domain,
      count: Math.abs(mark.days),
    })
}

function SingleMark({ mark }: { mark: ExpiryMark }) {
  const navigate = useNavigate()
  const label = useMarkLabel()(mark)
  const state = stateOf(mark)
  return (
    <a
      href={`/domains/${encodeURIComponent(mark.domain)}?app=${encodeURIComponent(mark.app)}`}
      aria-label={label}
      className={`group fill-current outline-none ${TONE[state]}`}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey) return
        e.preventDefault()
        void navigate({
          to: '/domains/$domain',
          params: { domain: mark.domain },
          search: { app: mark.app },
        })
      }}
    >
      <title>{label}</title>
      <circle r="10" className={HIT} />
      <Shape state={state} />
    </a>
  )
}

function GroupMark({ marks }: { marks: ExpiryMark[] }) {
  const { t } = useTranslation('domains')
  const markLabel = useMarkLabel()
  const states = marks.map(stateOf)
  const worst = WORST_FIRST.find((s) => states.includes(s)) ?? 'ok'
  const label = t('expiry.group', {
    count: marks.length,
    expired: states.filter((s) => s === 'expired').length,
    expiring: states.filter((s) => s === 'expiring').length,
  })
  const hidden = marks.length - GROUP_LIST_MAX
  return (
    <Popover>
      <PopoverTrigger
        nativeButton={false}
        render={
          <g
            aria-label={label}
            className={`group cursor-pointer fill-current outline-none ${TONE[worst]}`}
          />
        }
      >
        <title>{label}</title>
        <circle r="10" className={HIT} />
        <Shape state={worst} />
        <text x="7" y="-4" className="text-xs">
          {marks.length}
        </text>
      </PopoverTrigger>
      <PopoverContent scrim={false}>
        <ul className="space-y-1 text-xs">
          {marks.slice(0, GROUP_LIST_MAX).map((mark) => (
            <li key={`${mark.app}/${mark.domain}`}>
              <Link
                to="/domains/$domain"
                params={{ domain: mark.domain }}
                search={{ app: mark.app }}
                className={`wrap-anywhere underline underline-offset-2 ${TONE[stateOf(mark)]}`}
              >
                {markLabel(mark)}
              </Link>
            </li>
          ))}
        </ul>
        {hidden > 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('expiry.more', { count: hidden })}
          </p>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

/** Certificates on a line from today to the usual lifetime, close ones grouped. */
export function ExpiryStrip({ marks }: { marks: readonly ExpiryMark[] }) {
  const { t } = useTranslation('domains')
  if (marks.length === 0) return null
  const expiring = marks.filter((m) => stateOf(m) !== 'ok').length
  return (
    <div className="mt-3 space-y-1">
      <p className="text-xs text-muted-foreground">
        {t('expiry.summary', { count: marks.length, expiring })}
      </p>
      <div className="px-2">
        <svg
          role="group"
          aria-label={t('expiry.label', { days: TLS_BAR_DAYS })}
          className="h-6 w-full overflow-visible"
        >
          <line x1="0" x2="100%" y1="50%" y2="50%" className="stroke-border" />
          {groupMarks(marks).map((group) => {
            const [first] = group
            if (!first) return null
            return (
              <svg
                key={`${first.app}/${first.domain}`}
                x={`${String(share(first.days) * 100)}%`}
                y="50%"
                className="overflow-visible"
              >
                {group.length === 1 ? (
                  <SingleMark mark={first} />
                ) : (
                  <GroupMark marks={group} />
                )}
              </svg>
            )
          })}
        </svg>
      </div>
      <div
        className="flex justify-between text-xs text-muted-foreground"
        aria-hidden="true"
      >
        <span>{t('expiry.today')}</span>
        <span>{t('expiry.days', { count: TLS_BAR_DAYS })}</span>
      </div>
    </div>
  )
}

// ref: ffff5f7e8183
