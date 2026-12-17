import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  DatabaseGlassIcon,
  FolderGlassIcon,
  GaugeGlassIcon,
  LayersGlassIcon,
  Minimize2GlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

const LINK =
  'grid size-9 place-items-center rounded-lg text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&.active]:bg-muted [&.active]:text-foreground'

// Stands in for the app sidebar while the canvas is full screen.
export function CanvasMiniSidebar({ onExit }: { onExit: () => void }) {
  const { t } = useTranslation('infraCanvas')
  const items = [
    { to: '/', label: t('mini.dashboard'), icon: GaugeGlassIcon },
    { to: '/projects', label: t('mini.projects'), icon: FolderGlassIcon },
    { to: '/apps', label: t('mini.apps'), icon: LayersGlassIcon },
    { to: '/databases', label: t('mini.databases'), icon: DatabaseGlassIcon },
  ] as const
  return (
    <nav
      aria-label={t('mini.label')}
      className="absolute left-3 top-1/2 z-30 flex -translate-y-1/2 flex-col items-center gap-1 rounded-2xl border border-border bg-card/95 p-1.5 shadow-lg"
    >
      {items.map(({ to, label, icon: Icon }) => (
        <Link
          key={to}
          to={to}
          aria-label={label}
          title={label}
          className={LINK}
        >
          <Icon className="size-4" aria-hidden="true" />
        </Link>
      ))}
      <div className="my-0.5 h-px w-6 bg-border" />
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t('toolbar.exitFullscreen')}
        title={t('toolbar.exitFullscreen')}
        onClick={onExit}
      >
        <Minimize2GlassIcon className="size-4" aria-hidden="true" />
      </Button>
    </nav>
  )
}

// ref: 3d7238f638e3
