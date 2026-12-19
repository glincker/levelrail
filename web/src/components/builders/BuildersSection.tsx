import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { HammerGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardTitle } from '@/components/ui/card'
import { InfoTip } from '../kit/InfoTip'
import { useBuilders } from '../../queries/builders'
import { AddBuilderButton } from './AddBuilderButton'
import { BuilderCard } from './BuilderCard'

// The dialog chunk loads on first open so the nodes page stays light.
const AddBuilderDialog = lazy(() => import('./AddBuilderDialog'))

// Builders come from the builder read model; the control plane is not listed.
export function BuildersSection({
  addOpen,
  onAddOpenChange,
}: Readonly<{
  addOpen?: boolean
  onAddOpenChange?: (open: boolean) => void
}> = {}) {
  const { t } = useTranslation('nodes')
  const { data, isSuccess } = useBuilders()
  const builders = data?.builders ?? []
  const [innerOpen, setInnerOpen] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const open = addOpen ?? innerOpen
  const setOpen = (next: boolean) => {
    if (next) setLoaded(true)
    setInnerOpen(next)
    onAddOpenChange?.(next)
  }

  return (
    <section aria-labelledby="builders-title" className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <CardTitle className="flex items-center gap-2">
          <HammerGlassIcon aria-hidden="true" className="size-4" />
          <h2 id="builders-title">{t('builders.title')}</h2>
          <InfoTip label={t('builders.tipLabel')}>{t('builders.tip')}</InfoTip>
        </CardTitle>
        {builders.length > 0 ? (
          <span className="ml-auto">
            <AddBuilderButton onOpen={() => setOpen(true)} />
          </span>
        ) : null}
      </div>
      {isSuccess && builders.length === 0 ? (
        <Card>
          <CardContent className="flex flex-wrap items-center gap-3">
            <p className="min-w-0 flex-1 basis-56 line-clamp-2 text-sm text-muted-foreground">
              {t('builders.empty')}
            </p>
            <span className="flex items-center gap-1.5">
              <AddBuilderButton
                variant="default"
                onOpen={() => setOpen(true)}
              />
              <InfoTip label={t('builders.emptyTipLabel')}>
                {t('builders.emptyTip')}
              </InfoTip>
            </span>
          </CardContent>
        </Card>
      ) : (
        <ul className="grid gap-2 lg:grid-cols-2 2xl:grid-cols-3">
          {builders.map((b) => (
            <BuilderCard key={b.id} builder={b} />
          ))}
        </ul>
      )}
      {loaded || open ? (
        <Suspense fallback={null}>
          <AddBuilderDialog open={open} onOpenChange={setOpen} />
        </Suspense>
      ) : null}
    </section>
  )
}
