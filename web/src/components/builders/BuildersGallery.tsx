import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { Builder } from '../../queries/builders'
import { BuilderCardView } from './BuilderCardView'

// Static, decorative placeholder: a faint dashed outline, never animated, so it cannot read as loading.
function GhostSlot({ className }: { className?: string }) {
  return (
    <li
      aria-hidden="true"
      className={cn(
        'grid h-24 place-items-center rounded-(--glinr-radius-card) text-muted-foreground/40 outline-1 -outline-offset-1 outline-dashed outline-foreground/15',
        className,
      )}
    >
      <PlusGlassIcon size="1.6em" />
    </li>
  )
}

// The first placeholder is a real second way in, so it carries a visible label.
function AddSlot({
  className,
  label,
  onAdd,
}: Readonly<{ className?: string; label: string; onAdd: () => void }>) {
  return (
    <li className={className}>
      <button
        type="button"
        aria-haspopup="dialog"
        onClick={onAdd}
        className="flex h-24 w-full items-center justify-center gap-2 rounded-(--glinr-radius-card) text-sm text-muted-foreground outline-1 -outline-offset-1 outline-dashed outline-foreground/15 hover:bg-muted/30 focus-visible:ring-2 focus-visible:ring-state-accent motion-reduce:transition-none"
      >
        <PlusGlassIcon size="1.4em" aria-hidden="true" />
        {label}
      </button>
    </li>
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
      <ul className="grid grid-cols-1 gap-3 @lg:grid-cols-2 @3xl:grid-cols-3">
        <li>
          <button
            type="button"
            aria-haspopup="dialog"
            disabled={loading}
            onClick={onAdd}
            className={cn(
              'flex h-24 w-full items-center gap-3 rounded-(--glinr-radius-card) bg-card px-4 text-left shadow-(--glinr-elev-1) outline-none hover:shadow-(--glinr-elev-2) focus-visible:ring-2 focus-visible:ring-state-accent motion-reduce:transition-none',
              loading && 'invisible',
            )}
          >
            <span className="grid size-10 shrink-0 place-items-center rounded-full bg-muted">
              <PlusGlassIcon size="1.4em" aria-hidden="true" />
            </span>
            <span className="min-w-0">
              <span className="block truncate text-sm font-medium text-foreground">
                {t('builders.emptyHeadline')}
              </span>
              <span className="block truncate text-xs text-muted-foreground">
                {t('builders.emptyHelper')}
              </span>
            </span>
          </button>
        </li>
        <AddSlot
          className="hidden @lg:block"
          label={t('builders.addAnother')}
          onAdd={onAdd}
        />
        <GhostSlot className="hidden @3xl:grid" />
      </ul>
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

// ref: 7a8affdc3f4f
