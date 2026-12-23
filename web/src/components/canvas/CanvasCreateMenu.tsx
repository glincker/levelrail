import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { DOMAIN_MIME } from '../topology/InfraCanvas'
import type { Point } from '../../lib/infraCanvasLayout'
import type { ProjectTopologyNode } from '../../types/projectTopology'

// No scrim: palette items are dragged out of the popover onto the canvas.
export function CanvasCreateMenu({
  palette,
  connections,
  apps = [],
  onAddDomain,
}: {
  palette: ReactNode
  connections: ReactNode
  apps?: readonly ProjectTopologyNode[]
  onAddDomain?: (appId: string, domainId: null, at: Point) => void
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
        {onAddDomain && apps.length > 0 ? (
          <section aria-label={t('create.domain')} className="space-y-2">
            <h2 className="text-xs font-medium text-muted-foreground">
              {t('create.domain')}
            </h2>
            <div className="flex flex-wrap items-center gap-2">
              <span
                draggable
                onDragStart={(e) => {
                  e.dataTransfer.setData(DOMAIN_MIME, 'domain')
                  e.dataTransfer.effectAllowed = 'link'
                }}
                className="flex cursor-grab items-center gap-1.5 rounded-lg border border-dashed border-border px-2 py-1 text-xs active:cursor-grabbing"
              >
                <GlobeGlassIcon className="size-3.5" aria-hidden="true" />
                {t('create.domainDrag')}
              </span>
              {/* Keyboard path: pick the app instead of dragging. */}
              <select
                aria-label={t('create.domainFor')}
                defaultValue=""
                onChange={(e) => {
                  const r = e.currentTarget.getBoundingClientRect()
                  if (e.target.value)
                    onAddDomain(e.target.value, null, {
                      x: r.left,
                      y: r.bottom,
                    })
                  e.currentTarget.value = ''
                }}
                className="h-7 min-w-0 flex-1 rounded-md border border-border bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <option value="">{t('create.domainFor')}</option>
                {apps.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.label}
                  </option>
                ))}
              </select>
            </div>
          </section>
        ) : null}
        <div className="h-px bg-border" />
        {connections}
      </PopoverContent>
    </Popover>
  )
}

// ref: 743de34343c3
