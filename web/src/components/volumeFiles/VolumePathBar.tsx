import { useTranslation } from 'react-i18next'

// Each segment jumps straight to that folder.
export function VolumePathBar({
  dir,
  onOpen,
}: {
  dir: string
  onOpen: (dir: string) => void
}) {
  const { t } = useTranslation('backups')
  const parts = dir.split('/').filter(Boolean)
  const crumbClass =
    'rounded-sm px-0.5 outline-none hover:text-foreground hover:underline focus-visible:ring-2 focus-visible:ring-ring'
  return (
    <nav className="flex min-w-0 flex-wrap items-center font-mono text-xs text-muted-foreground">
      <button
        type="button"
        className={crumbClass}
        aria-label={t('volumeFiles.root')}
        onClick={() => onOpen('')}
      >
        /
      </button>
      {parts.map((part, i) => {
        const to = parts.slice(0, i + 1).join('/')
        return (
          <span key={to} className="flex items-center">
            {i > 0 ? <span aria-hidden>/</span> : null}
            <button
              type="button"
              className={crumbClass}
              aria-current={to === dir ? 'page' : undefined}
              onClick={() => onOpen(to)}
            >
              {part}
            </button>
          </span>
        )
      })}
    </nav>
  )
}

// ref: edbea71d8b81
