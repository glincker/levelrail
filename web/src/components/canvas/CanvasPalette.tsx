import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { engineBrand } from '../../lib/engineBrand'
import { PALETTE_MIME } from '../topology/InfraCanvas'
import { PALETTE_ITEMS, type PaletteItem } from './paletteItems'

// Click adds (keyboard and touch), drag places the new box on the canvas.
export function CanvasPalette({
  draggable,
  onAdd,
}: {
  draggable: boolean
  onAdd: (item: PaletteItem) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  return (
    <div
      role="toolbar"
      aria-label={t('palette.label')}
      className="flex flex-wrap items-center gap-2"
    >
      {PALETTE_ITEMS.map((item) => {
        const brand = item === 'app' ? null : engineBrand(item)
        return (
          <Button
            key={item}
            type="button"
            size="sm"
            variant="outline"
            draggable={draggable}
            className={draggable ? 'cursor-grab' : 'max-sm:h-11'}
            aria-label={t(`palette.add.${item}`)}
            onClick={() => onAdd(item)}
            onDragStart={(e) => {
              e.dataTransfer.setData(PALETTE_MIME, item)
              e.dataTransfer.effectAllowed = 'copy'
            }}
          >
            {brand ? (
              <BrandIcon name={brand} className="size-4" />
            ) : (
              <LayersGlassIcon size="1.4em" aria-hidden="true" />
            )}
            {t(`palette.item.${item}`)}
          </Button>
        )
      })}
      {draggable ? (
        <p className="text-xs text-muted-foreground">{t('palette.hint')}</p>
      ) : null}
    </div>
  )
}

// ref: 19bea7cb6e98
