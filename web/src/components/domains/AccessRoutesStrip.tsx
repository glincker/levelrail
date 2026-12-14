import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type {
  AccessMode,
  AccessOption,
  AccessSetup,
} from '../../queries/accessSetup'
import { BrandIcon } from '../BrandIcon'
import { AccessPathLine } from './AccessPathLine'

type State = AccessOption['state']

const TINT: Record<State, string> = {
  ready: 'from-tone-success-soft/80 to-card',
  incomplete: 'from-tone-warning-soft/80 to-card',
  not_set_up: 'from-muted/70 to-card',
}

const LENS = 'bg-tone-success-soft'

const Z = ['z-1', 'z-2', 'z-3']

function ModeIcon({ mode }: { mode: AccessMode }) {
  if (mode === 'tunnel') {
    return <BrandIcon name="cloudflare" className="size-5" />
  }
  const Icon = mode === 'ip' ? ServerGlassIcon : GlobeGlassIcon
  return <Icon className="size-5" aria-hidden="true" />
}

// Shape plus word, so the state never relies on colour alone.
function StateMark({ state }: { state: State }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        'size-2 shrink-0',
        state === 'ready' && 'rounded-full bg-tone-success',
        state === 'incomplete' && 'rotate-45 rounded-xs bg-tone-warning',
        state === 'not_set_up' &&
          'rounded-full ring-1 ring-muted-foreground ring-inset',
      )}
    />
  )
}

function detailOf(o: AccessOption): string {
  const open = o.checks.find((c) => c.state !== 'ok' && c.detail)
  if (open) return `${open.label}: ${open.detail}`
  const rec = o.dns_records[0]
  if (rec) return `${rec.type} ${rec.name} ${rec.value}`
  const done = o.checks.find((c) => c.detail)
  return done ? `${done.label}: ${done.detail}` : ''
}

export interface AccessRoutesStripProps {
  setup: AccessSetup
  values: Partial<Record<AccessMode, string>>
  viewing: AccessMode | null
  addressProblem: boolean
  isRoot: boolean
  onSelect: (mode: AccessMode) => void
  onAdd: () => void
}

// Three overlapping route panels and the path traffic takes into the server.
export default function AccessRoutesStrip({
  setup,
  values,
  viewing,
  addressProblem,
  isRoot,
  onSelect,
  onAdd,
}: AccessRoutesStripProps) {
  const { t } = useTranslation('accessSetup')
  const live = setup.options.some((o) => o.state === 'ready')
  const edgeLive = setup.options.some(
    (o) => o.mode === 'tunnel' && o.state === 'ready',
  )
  return (
    <div className="space-y-3">
      <ul
        aria-label={t('strip.label')}
        className="group/strip flex flex-col max-[719px]:gap-0 min-[720px]:flex-row"
      >
        {setup.options.map((o, i) => {
          const prev = setup.options[i - 1]
          const lens = prev?.state === 'ready' && o.state === 'ready'
          const selected = viewing === o.mode
          const detail =
            o.mode === 'ip' && addressProblem ? t('mode.ip.check') : detailOf(o)
          const action =
            isRoot && o.state !== 'ready'
              ? o.mode === 'domain'
                ? { label: t('strip.addDomain'), run: onAdd }
                : o.mode === 'tunnel'
                  ? {
                      label: t('strip.connectTunnel'),
                      run: () => {
                        onSelect(o.mode)
                      },
                    }
                  : null
              : null
          return (
            <li
              key={o.mode}
              className={cn(
                'group/panel relative min-w-0 rounded-lg bg-linear-to-br shadow-sm ring-1 ring-foreground/10 ring-inset',
                'shadow-[inset_0_1px_0_oklch(1_0_0/0.14)]',
                'transition-[transform,opacity] duration-200 ease-[cubic-bezier(0.34,1.4,0.64,1)]',
                'motion-reduce:transition-none motion-reduce:hover:transform-none',
                'hover:z-10 hover:-translate-y-0.5 hover:scale-[1.02] focus-within:z-10 focus-within:-translate-y-0.5 focus-within:scale-[1.02]',
                'group-hover/strip:not-hover:opacity-80',
                TINT[o.state],
                Z[i],
                i > 0 && 'max-[719px]:-mt-4 min-[720px]:-ml-7',
                'min-[720px]:flex-1',
              )}
            >
              {lens ? (
                <span
                  aria-hidden="true"
                  className={cn(
                    'pointer-events-none absolute inset-y-3 left-0 hidden w-7 rounded-full opacity-90 blur-[2px] min-[720px]:block',
                    LENS,
                  )}
                />
              ) : null}
              <button
                type="button"
                aria-pressed={selected}
                aria-label={`${t(`mode.${o.mode}.name`)}, ${t(`state.${o.state}`)}`}
                onClick={() => {
                  onSelect(o.mode)
                }}
                className={cn(
                  'block w-full min-w-0 rounded-lg p-3 text-left outline-none focus-visible:ring-2 focus-visible:ring-state-accent',
                  i > 0 && 'min-[720px]:pl-10',
                  i < setup.options.length - 1 && 'min-[720px]:pr-9',
                  selected && 'bg-foreground/5',
                )}
              >
                <span className="flex items-center gap-2 text-sm font-medium">
                  <ModeIcon mode={o.mode} />
                  <span className="min-w-0 flex-1 truncate">
                    {t(`mode.${o.mode}.name`)}
                  </span>
                  <span className="flex shrink-0 items-center gap-1.5 text-xs font-normal text-muted-foreground">
                    <StateMark state={o.state} />
                    {t(`state.${o.state}`)}
                  </span>
                </span>
                <span
                  className={cn(
                    'mt-1.5 block truncate text-xs text-muted-foreground',
                    o.mode === 'ip' && 'font-mono',
                    action && 'min-[720px]:pr-24',
                  )}
                >
                  {values[o.mode]}
                  {o.mode === setup.mode ? (
                    <span className="ml-2 text-foreground">
                      {t(`inUse.${setup.mode_source}`)}
                    </span>
                  ) : null}
                </span>
                <span
                  className={cn(
                    'grid grid-rows-[0fr] transition-[grid-template-rows] duration-200 motion-reduce:transition-none',
                    'group-focus-within/panel:grid-rows-[1fr] group-hover/panel:grid-rows-[1fr]',
                    selected && 'grid-rows-[1fr]',
                  )}
                >
                  <span className="overflow-hidden">
                    <span
                      className={cn(
                        'mt-1.5 block text-xs break-words text-muted-foreground',
                        action && 'pr-24',
                      )}
                    >
                      {detail || t(`mode.${o.mode}.help`)}
                    </span>
                  </span>
                </span>
              </button>
              {action ? (
                <button
                  type="button"
                  onClick={action.run}
                  className="absolute right-2.5 bottom-2.5 rounded-md px-2 py-1 text-xs font-medium text-state-accent underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-state-accent"
                >
                  {action.label}
                </button>
              ) : null}
            </li>
          )
        })}
      </ul>
      <AccessPathLine live={live} edgeLive={edgeLive} />
    </div>
  )
}
