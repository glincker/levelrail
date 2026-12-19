import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  MonitorGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { Builder } from '../../queries/builders'
import { BuilderCardView } from './BuilderCardView'

function GhostSlot({
  className,
  children,
}: {
  className?: string
  children: ReactNode
}) {
  return (
    <li
      aria-hidden="true"
      className={cn(
        'flex h-24 items-center gap-3 rounded-(--glinr-radius-card) bg-muted/30 p-3 ring-1 ring-foreground/5 motion-safe:[:root:not([data-motion=on])_&]:animate-pulse motion-reduce:[:root[data-motion=off]_&]:animate-pulse',
        className,
      )}
    >
      {children}
      <span className="flex min-w-0 flex-1 flex-col gap-2">
        <span className="h-2.5 w-2/3 rounded-full bg-muted" />
        <span className="h-2 w-1/3 rounded-full bg-muted/70" />
      </span>
    </li>
  )
}

function GhostDisc({ children }: { children: ReactNode }) {
  return (
    <span className="grid size-10 shrink-0 place-items-center rounded-full bg-muted text-muted-foreground/60">
      {children}
    </span>
  )
}

// Pure gallery: builders arrive as props and each card comes from renderCard, so a preview can use fixtures.
export function BuildersGallery({
  builders,
  onAdd,
  loading = false,
  renderCard = (b) => <BuilderCardView key={b.id} builder={b} />,
}: Readonly<{
  builders: readonly Builder[]
  onAdd: () => void
  /** Keeps the empty layout (headline hidden) so the first load does not shift the page. */
  loading?: boolean
  renderCard?: (builder: Builder) => ReactNode
}>) {
  const { t } = useTranslation('nodes')
  if (builders.length === 0) {
    return (
      <div className="flex flex-col gap-3">
        <ul className="grid grid-cols-1 gap-3 @lg:grid-cols-2 @3xl:grid-cols-3">
          <GhostSlot>
            <GhostDisc>
              <MonitorGlassIcon className="size-5" />
            </GhostDisc>
          </GhostSlot>
          <GhostSlot className="hidden @lg:flex">
            <GhostDisc>
              <ServerGlassIcon className="size-5" />
            </GhostDisc>
          </GhostSlot>
          <GhostSlot className="hidden @3xl:flex">
            <GhostDisc>
              <MonitorGlassIcon className="size-5" />
            </GhostDisc>
          </GhostSlot>
        </ul>
        <div className={cn('flex flex-col gap-0.5', loading && 'invisible')}>
          <p className="text-sm font-medium text-foreground">
            {t('builders.emptyHeadline')}
          </p>
          <p className="text-xs text-muted-foreground">
            {t('builders.emptyHelper')}
          </p>
        </div>
      </div>
    )
  }
  return (
    <ul className="grid grid-cols-1 gap-3 @lg:grid-cols-2 @3xl:grid-cols-3">
      {builders.map((b) => renderCard(b))}
      <li>
        <button
          type="button"
          aria-haspopup="dialog"
          onClick={onAdd}
          className="flex h-36 w-full flex-col items-center justify-center gap-2 rounded-(--glinr-radius-card) bg-muted/30 text-sm text-muted-foreground ring-1 ring-foreground/5 outline-none hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-state-accent motion-reduce:transition-none"
        >
          <PlusGlassIcon size="1.6em" aria-hidden="true" />
          {t('builders.addAnother')}
        </button>
      </li>
    </ul>
  )
}
