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
import './accessStrip.css'

type State = AccessOption['state']

const TINT: Record<State, string> = {
  ready: 'ars-ready',
  incomplete: 'ars-incomplete',
  not_set_up: 'ars-idle',
}

const MARK: Record<State, string> = {
  ready: 'ars-mark-ready',
  incomplete: 'ars-mark-incomplete',
  not_set_up: 'ars-mark-idle',
}

function ModeIcon({ mode }: { mode: AccessMode }) {
  if (mode === 'tunnel') {
    return <BrandIcon name="cloudflare" className="size-5" />
  }
  const Icon = mode === 'ip' ? ServerGlassIcon : GlobeGlassIcon
  return <Icon className="size-5" aria-hidden="true" />
}

// Shape plus word, so the state never relies on colour alone.
function StateMark({ state }: { state: State }) {
  return <span aria-hidden="true" className={MARK[state]} />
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

// Three equal route cards and the path traffic takes into the server.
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
    <div className="ars-surface">
      <ul aria-label={t('strip.label')} className="ars-list">
        {setup.options.map((o) => {
          const selected = viewing === o.mode
          const detail =
            o.mode === 'ip' && addressProblem ? t('mode.ip.check') : detailOf(o)
          const detailText = detail || t(`mode.${o.mode}.help`)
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
              data-active={o.mode === setup.mode}
              className={cn('ars-card', TINT[o.state])}
            >
              <button
                type="button"
                aria-pressed={selected}
                aria-label={`${t(`mode.${o.mode}.name`)}, ${t(`state.${o.state}`)}`}
                onClick={() => {
                  onSelect(o.mode)
                }}
                className="ars-main"
              >
                <span className="ars-head">
                  <ModeIcon mode={o.mode} />
                  <span className="ars-name">{t(`mode.${o.mode}.name`)}</span>
                  <span className="ars-chip">
                    <StateMark state={o.state} />
                    {t(`state.${o.state}`)}
                  </span>
                </span>
                <span
                  className={cn(
                    'ars-line ars-value',
                    o.mode === 'ip' && 'font-mono',
                  )}
                >
                  {values[o.mode]}
                  {o.mode === setup.mode ? (
                    <span className="ml-2 text-muted-foreground">
                      {t(`inUse.${setup.mode_source}`)}
                    </span>
                  ) : null}
                </span>
                <span className="ars-line" title={detailText}>
                  {detailText}
                </span>
              </button>
              <span className="ars-foot">
                {action ? (
                  <button
                    type="button"
                    onClick={action.run}
                    className="ars-action"
                  >
                    {action.label}
                  </button>
                ) : null}
              </span>
            </li>
          )
        })}
      </ul>
      <AccessPathLine live={live} edgeLive={edgeLive} />
    </div>
  )
}

// ref: f96305894f3c
