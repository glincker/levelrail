import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

/** RuntimeCategoryCard folds one category so 60 rows do not stack into one long page. */
export function RuntimeCategoryCard({
  id,
  title,
  count,
  weaker,
  changed,
  forceOpen,
  defaultOpen,
  children,
}: {
  id: string
  title: string
  count: number
  /** Settings in this category held below their safe default. */
  weaker: number
  /** Settings in this category not at their default. */
  changed: number
  /** Open while a search, filter or category jump is active. */
  forceOpen: boolean
  defaultOpen: boolean
  children: ReactNode
}) {
  const { t } = useTranslation('runtimeSettings')
  const [chosen, setChosen] = useState<boolean | undefined>(undefined)
  const open = forceOpen || (chosen ?? defaultOpen)
  return (
    <Card id={id} className="scroll-mt-28">
      <Collapsible
        open={open}
        onOpenChange={(next) => {
          setChosen(next)
        }}
      >
        <div className="flex flex-wrap items-center gap-2 px-(--card-spacing)">
          <h2
            id={`${id}-title`}
            className="text-base font-semibold text-foreground"
          >
            {title}
          </h2>
          <span className="text-sm text-muted-foreground">
            {t('category.settings', { count })}
          </span>
          {weaker > 0 ? (
            <Badge variant="destructive">
              {t('category.weaker', { count: weaker })}
            </Badge>
          ) : null}
          <div className="ml-auto flex items-center gap-2">
            {changed > 0 ? (
              <Badge variant="outline">
                {t('category.changed', { n: changed })}
              </Badge>
            ) : null}
            <CollapsibleTrigger
              disabled={forceOpen}
              aria-describedby={`${id}-title`}
              className="w-auto"
              render={<Button type="button" variant="outline" size="sm" />}
            >
              {open ? t('category.hide') : t('category.show')}
            </CollapsibleTrigger>
          </div>
        </div>
        <CollapsiblePanel>
          <CardContent className="pt-(--card-spacing)">{children}</CardContent>
        </CollapsiblePanel>
      </Collapsible>
    </Card>
  )
}
