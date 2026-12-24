import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { cn } from '@/lib/utils'
import type {
  AccessMode,
  AccessOption,
  AccessSetup,
} from '../../queries/accessSetup'
import { BrandIcon } from '../BrandIcon'
import { AccessPathLine } from './AccessPathLine'

type State = AccessOption['state']

const TONE: Record<State, GlassTileTone> = {
  ready: 'success',
  incomplete: 'warning',
  not_set_up: 'muted',
}

function ModeIcon({ mode }: { mode: AccessMode }) {
  if (mode === 'tunnel') {
    return <BrandIcon name="cloudflare" className="size-5" />
  }
  const Icon = mode === 'ip' ? ServerGlassIcon : GlobeGlassIcon
  return <Icon />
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

// One compact row per way to reach the server, then the path traffic takes.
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
    <div className="min-w-0 space-y-2">
      <ul aria-label={t('strip.label')} className="divide-y divide-border">
        {setup.options.map((o) => {
          // An untouched route already says so in its value line.
          const detail =
            o.mode === 'ip' && addressProblem
              ? t('mode.ip.check')
              : o.state === 'not_set_up'
                ? ''
                : detailOf(o)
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
            <li key={o.mode} className="py-1.5">
              <button
                type="button"
                aria-pressed={viewing === o.mode}
                aria-label={`${t(`mode.${o.mode}.name`)}, ${t(`state.${o.state}`)}`}
                onClick={() => {
                  onSelect(o.mode)
                }}
                className={cn(
                  'flex w-full min-w-0 items-center gap-3 rounded-element p-1 text-left outline-none',
                  'transition-colors hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
                  viewing === o.mode && 'bg-state-selected',
                )}
              >
                <GlassTile tone={TONE[o.state]} size="sm">
                  <ModeIcon mode={o.mode} />
                </GlassTile>
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-x-2 text-sm font-medium">
                    {t(`mode.${o.mode}.name`)}
                    {o.mode === setup.mode ? (
                      <Badge variant="info">
                        {t(`inUse.${setup.mode_source}`)}
                      </Badge>
                    ) : null}
                    {o.state === 'incomplete' ? (
                      <Badge variant="warning">{t(`state.${o.state}`)}</Badge>
                    ) : null}
                  </span>
                  <span
                    className={cn(
                      'block text-xs wrap-anywhere text-muted-foreground',
                      o.mode === 'ip' && 'font-mono',
                    )}
                  >
                    {values[o.mode]}
                  </span>
                  {detail ? (
                    <span className="block text-xs wrap-anywhere text-muted-foreground">
                      {detail}
                    </span>
                  ) : null}
                </span>
              </button>
              {action ? (
                <Button
                  type="button"
                  size="xs"
                  variant="link"
                  onClick={action.run}
                  className="ml-12 min-h-6 px-0"
                >
                  {action.label}
                </Button>
              ) : null}
            </li>
          )
        })}
      </ul>
      <AccessPathLine live={live} edgeLive={edgeLive} />
    </div>
  )
}

// ref: f96305894f3c
