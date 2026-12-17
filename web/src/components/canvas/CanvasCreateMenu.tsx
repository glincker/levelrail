import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'

// No scrim: palette items are dragged out of the popover onto the canvas.
export function CanvasCreateMenu({
  palette,
  connections,
}: {
  palette: ReactNode
  connections: ReactNode
}) {
  const { t } = useTranslation('infraCanvas')
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button type="button" size="sm" className="shadow-md max-sm:h-11" />
        }
      >
        <PlusGlassIcon className="size-4" aria-hidden="true" />
        {t('create.button')}
      </PopoverTrigger>
      <PopoverContent
        align="end"
        scrim={false}
        className="max-h-[min(36rem,80dvh)] w-[min(26rem,calc(100vw-2rem))] space-y-4 overflow-y-auto"
      >
        <section aria-label={t('create.add')} className="space-y-2">
          <h2 className="text-xs font-medium text-muted-foreground">
            {t('create.add')}
          </h2>
          {palette}
        </section>
        <div className="h-px bg-border" />
        {connections}
      </PopoverContent>
    </Popover>
  )
}

// ref: 743de34343c3
