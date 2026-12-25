import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

export interface LogoTile {
  id: string
  name: string
  mark: ReactNode
  /** One short line under the name. */
  hint?: string
  suggested?: boolean
  /** Already set up. */
  connected?: boolean
}

interface TileProps {
  className: string
  children: ReactNode
}

// More than three rows of three would scroll on a laptop.
const THREE_ROWS = 9

/** LogoTiles is the first question of most wizards: equal tiles with the logo on top, and picking one is the answer. */
export function LogoTiles({
  label,
  tiles,
  onPick,
  link,
}: {
  label: string
  tiles: readonly LogoTile[]
  onPick?: (id: string) => void
  /** Renders the tile as a link instead of a button. */
  link?: (id: string, props: TileProps) => ReactNode
}) {
  const { t } = useTranslation('onboarding')
  return (
    <ul
      aria-label={label}
      className={cn(
        'grid auto-rows-fr grid-cols-2 gap-2.5 sm:grid-cols-3',
        tiles.length > THREE_ROWS && 'lg:grid-cols-4',
      )}
    >
      {tiles.map((tile) => {
        const flag = tile.connected
          ? 'connected'
          : tile.suggested
            ? 'suggested'
            : null
        const props: TileProps = {
          className:
            'glinr-lift relative flex size-full min-h-26 flex-col items-center justify-center gap-2 px-2.5 pt-5 pb-2.5 text-center outline-none',
          children: (
            <>
              {tile.mark}
              <span className="w-full">
                <span className="block text-sm font-medium text-balance wrap-break-word">
                  {tile.name}
                </span>
                {tile.hint ? (
                  <span className="block text-sm text-balance text-muted-foreground">
                    {tile.hint}
                  </span>
                ) : null}
              </span>
              {flag ? (
                <Badge
                  variant={tile.connected ? 'success' : 'accent'}
                  className="absolute top-1.5 right-1.5"
                >
                  {t(`wizard.${flag}`)}
                </Badge>
              ) : null}
            </>
          ),
        }
        return (
          // On a phone an odd last tile takes the whole row.
          <li key={tile.id} className="max-sm:last:odd:col-span-2">
            {link ? (
              link(tile.id, props)
            ) : (
              <button
                type="button"
                onClick={() => onPick?.(tile.id)}
                {...props}
              />
            )}
          </li>
        )
      })}
    </ul>
  )
}

// ref: 5732304228d9
