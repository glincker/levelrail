import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { CollapsibleInvite } from '@/components/ui/collapsible-invite'
import { OrbitScene, type OrbitRiderKind } from './OrbitScene'

const STRIP_BRANDS: readonly {
  brand: BrandIconName
  label: string
  kind: OrbitRiderKind
}[] = [
  { brand: 'linux', label: 'Linux', kind: 'host' },
  { brand: 'docker', label: 'Docker', kind: 'host' },
  { brand: 'hetzner', label: 'Hetzner', kind: 'cloud' },
  { brand: 'aws', label: 'AWS', kind: 'cloud' },
  { brand: 'kubernetes', label: 'Kubernetes', kind: 'cluster' },
]

const COMPANION_KEY = 'levelrail-invite-servers-connect'

interface CompanionProps {
  onAdd: () => void
  onCloud: () => void
  onPick: (kind: OrbitRiderKind, brand: BrandIconName) => void
}

// One invitation, two shapes by container width: a side panel with a small scene at
// 1024 and up, a slim row below. It minimizes to a pill and is never removed.
export function ConnectCompanion({ onAdd, onCloud, onPick }: CompanionProps) {
  const { t } = useTranslation('nodes')
  return (
    <CollapsibleInvite
      logos={['linux', 'hetzner', 'kubernetes']}
      glyph={<ServerGlassIcon className="size-4" />}
      label={t('companion.title')}
      primary={{ label: t('list.addServer'), onClick: onAdd }}
      storageKey={COMPANION_KEY}
    >
      <aside
        aria-label={t('companion.label')}
        className="hidden flex-col items-center gap-3 rounded-(--glinr-radius-card) p-3 text-center @5xl:flex"
      >
        <OrbitScene size="compact" onPick={onPick} className="max-w-55" />
        <h2 className="text-base font-semibold text-foreground">
          {t('companion.title')}
        </h2>
        <div className="flex flex-wrap justify-center gap-2">
          <Button size="sm" aria-haspopup="dialog" onClick={onAdd}>
            {t('list.addServer')}
          </Button>
          <Button size="sm" variant="outline" onClick={onCloud}>
            {t('empty.cloudLink')}
          </Button>
        </div>
      </aside>
      <section
        aria-label={t('companion.label')}
        className="flex min-h-18 flex-wrap items-center gap-3 rounded-(--glinr-radius-card) bg-card p-3 pr-12 shadow-(--glinr-elev-1) @5xl:hidden"
      >
        <span className="text-sm font-medium text-foreground">
          {t('companion.title')}
        </span>
        <ul className="flex items-center gap-1.5">
          {STRIP_BRANDS.map(({ brand, label, kind }) => (
            <li key={brand}>
              <button
                type="button"
                aria-label={t('empty.riderLabel', { brand: label })}
                onClick={() => onPick(kind, brand)}
                className="grid size-9 place-items-center rounded-full bg-card shadow-(--glinr-elev-2) outline-none hover:shadow-(--glinr-elev-3) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) motion-reduce:transition-none"
              >
                <BrandIcon name={brand} className="size-5" />
              </button>
            </li>
          ))}
        </ul>
        <Button
          size="sm"
          className="ml-auto"
          aria-haspopup="dialog"
          onClick={onAdd}
        >
          {t('list.addServer')}
        </Button>
      </section>
    </CollapsibleInvite>
  )
}
