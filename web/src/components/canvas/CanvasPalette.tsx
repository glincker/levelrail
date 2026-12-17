import { lazy, Suspense, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { LayersGlassIcon, PackageGlassIcon } from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { brandSurfaceClass, engineBrand } from '../../lib/engineBrand'
import { PALETTE_MIME } from '../topology/InfraCanvas'
import { PALETTE_ITEMS, type PaletteItem } from './paletteItems'
import type { TemplatePickerHandlers } from './TemplatePicker'

const TemplatePicker = lazy(() => import('./TemplatePicker'))

// Click adds (keyboard and touch), drag places the new box on the canvas.
export function CanvasPalette({
  draggable,
  onAdd,
  template,
}: {
  draggable: boolean
  onAdd: (item: PaletteItem) => void
  // Omit to hide the From template entry.
  template?: TemplatePickerHandlers
}) {
  const t = useUntypedNamespaceT('canvas')
  const [picking, setPicking] = useState(false)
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
              <BrandIcon
                name={brand}
                className={cn('size-4', brandSurfaceClass(brand))}
              />
            ) : (
              <LayersGlassIcon size="1.4em" aria-hidden="true" />
            )}
            {t(`palette.item.${item}`)}
          </Button>
        )
      })}
      {template ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className={draggable ? undefined : 'max-sm:h-11'}
          onClick={() => setPicking(true)}
        >
          <PackageGlassIcon size="1.4em" aria-hidden="true" />
          {t('palette.fromTemplate')}
        </Button>
      ) : null}
      {template && picking ? (
        <Suspense fallback={null}>
          <TemplatePicker
            open
            onOpenChange={setPicking}
            suggest={template.suggest}
            validate={template.validate}
            onAdd={(id, name) => {
              template.onAdd(id, name)
              setPicking(false)
            }}
          />
        </Suspense>
      ) : null}
      {draggable ? (
        <p className="text-xs text-muted-foreground">{t('palette.hint')}</p>
      ) : null}
    </div>
  )
}

// ref: 19bea7cb6e98
