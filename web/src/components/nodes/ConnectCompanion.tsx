import { useTranslation } from 'react-i18next'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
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
    <>
      <aside
        aria-label={t('companion.label')}
        className="hidden items-center gap-3 overflow-hidden rounded-(--glinr-radius-card) bg-card p-2 shadow-(--glinr-elev-1) @5xl:flex"
      >
        <OrbitScene
          size="compact"
          onPick={onPick}
          className="mx-0 w-34 max-w-34 shrink-0"
        />
        <div className="flex min-w-0 flex-col items-start gap-2">
          <h2 className="text-base font-semibold text-foreground">
            {t('companion.title')}
          </h2>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              aria-haspopup="dialog"
              onClick={onAdd}
            >
              {t('list.addServer')}
            </Button>
            <Button size="sm" variant="ghost" onClick={onCloud}>
              {t('empty.cloudLink')}
            </Button>
          </div>
        </div>
      </aside>
      <section
        aria-label={t('companion.label')}
        className="flex h-20 items-center gap-3 overflow-hidden rounded-(--glinr-radius-card) bg-card p-3 shadow-(--glinr-elev-1) @5xl:hidden"
      >
        <span className="hidden text-sm font-medium text-foreground @md:inline">
          {t('companion.title')}
        </span>
        <ul className="flex items-center gap-1.5">
          {STRIP_BRANDS.map(({ brand, label, kind }) => (
            <li key={brand}>
              <button
                type="button"
                aria-label={t('empty.riderLabel', { brand: label })}
                onClick={() => onPick(kind, brand)}
                className="grid size-9 place-items-center rounded-full bg-muted ring-1 ring-foreground/10 outline-none hover:bg-muted/80 hover:ring-(--glinr-accent-ring) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) motion-reduce:transition-none"
              >
                <BrandIcon name={brand} className="size-5" />
              </button>
            </li>
          ))}
        </ul>
        <Button
          size="sm"
          variant="outline"
          className="ml-auto"
          aria-haspopup="dialog"
          onClick={onAdd}
        >
          {t('list.addServer')}
        </Button>
      </section>
    </>
  )
}

// ref: be761c137a6a
