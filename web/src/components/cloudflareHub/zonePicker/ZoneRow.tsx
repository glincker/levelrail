import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { ZoneFavicon } from './ZoneFavicon'
import { TruncatedText } from '@/components/ui/TruncatedText'

export interface ZoneRowZone {
  id: string
  name: string
  status: string
  favicon?: boolean
}

function statusTone(status: string): 'active' | 'pending' | 'inactive' {
  if (status === 'active') return 'active'
  if (status === 'pending' || status === 'initializing') return 'pending'
  return 'inactive'
}

const DOT = {
  active: 'bg-tone-success-solid',
  pending: 'bg-tone-warning-solid',
  inactive: 'bg-tone-neutral-solid',
} as const

// Option row shared by the picker, and reusable by other zone lists.
export function ZoneRow({
  zone,
  selected,
  active,
  badge,
  optionId,
  onSelect,
}: Readonly<{
  zone: ZoneRowZone
  selected: boolean
  active?: boolean
  badge?: string
  optionId?: string
  onSelect: (id: string) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const tone = statusTone(zone.status)
  return (
    <div
      id={optionId}
      role="option"
      aria-selected={selected}
      tabIndex={-1}
      onClick={() => onSelect(zone.id)}
      className={cn(
        'flex min-h-8 min-w-0 cursor-pointer items-center gap-2 rounded-glinr-pill border px-2.5 py-1 text-sm transition-colors hover:bg-accent min-[900px]:rounded-lg min-[900px]:border-transparent',
        selected
          ? 'border-ring bg-accent font-medium min-[900px]:border-transparent'
          : 'border-input',
        active ? 'ring-2 ring-ring' : '',
      )}
    >
      <ZoneFavicon zoneId={zone.id} name={zone.name} favicon={zone.favicon} />
      <TruncatedText
        as="span"
        text={zone.name}
        className="min-w-0 truncate font-mono text-xs"
      />
      <span
        role="img"
        aria-label={t(`zonePicker.status.${tone}`)}
        title={t(`zonePicker.status.${tone}`)}
        className={cn('ml-auto size-2 shrink-0 rounded-full', DOT[tone])}
      />
      {typeof badge === 'string' && badge !== '' ? (
        <span className="shrink-0 rounded-glinr-pill bg-tone-warning-soft px-1.5 text-xs text-tone-warning-fg">
          {badge}
        </span>
      ) : null}
    </div>
  )
}

// ref: 3b9e0d5f71a8

// ref: 6aea811f6480
