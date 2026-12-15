import {
  BoxesGlassIcon,
  DatabaseGlassIcon,
  GlobeGlassIcon,
  ScaleGlassIcon,
  ServerGlassIcon,
  ShieldGlassIcon,
} from '@thesvg/ui-react'
import {
  CARD_SURFACE,
  CardAction,
  CardHead,
  type Glyph,
  type Tone,
} from '@/components/cloudflareHub/overview/overviewTone'
import type { DoCheck, DoKind } from '@/queries/digitaloceanHub'
import { useDoT } from './doFormat'

// Counter keys in the check are the inventory kind names.
const ICON: Record<DoKind, Glyph> = {
  droplets: ServerGlassIcon,
  domains: GlobeGlassIcon,
  volumes: DatabaseGlassIcon,
  firewalls: ShieldGlassIcon,
  load_balancers: ScaleGlassIcon,
  kubernetes_clusters: BoxesGlassIcon,
}

// A kind the token cannot read has no count; the card says so instead of showing zero.
export function OverviewCards({
  kinds,
  check,
  selected,
  onSelect,
}: Readonly<{
  kinds: readonly DoKind[]
  check: DoCheck | undefined
  selected: DoKind
  onSelect: (k: DoKind) => void
}>) {
  const t = useDoT()
  return (
    <ul
      aria-label={t('kinds')}
      className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6"
    >
      {kinds.map((k) => {
        const count = check?.counts?.[k]
        const tone: Tone = count === undefined ? 'neutral' : 'success'
        const on = k === selected
        return (
          <li key={k} className="contents">
            <section
              aria-label={t(`kind.${k}`)}
              className={`${CARD_SURFACE} ${on ? 'ring-2 ring-ring' : ''}`}
            >
              <CardHead tone={tone} icon={ICON[k]} title={t(`kind.${k}`)} />
              <p className="text-2xl font-semibold tabular-nums text-foreground">
                {count ?? '-'}
              </p>
              <CardAction onClick={() => onSelect(k)}>
                {on ? t('overview.shown') : t('overview.show')}
              </CardAction>
            </section>
          </li>
        )
      })}
    </ul>
  )
}

// ref: 02c81c8d6644
