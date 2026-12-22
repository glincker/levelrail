import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { HammerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CardTitle } from '@/components/ui/card'
import { InfoTip } from '../kit/InfoTip'
import { useBuilders } from '../../queries/builders'
import { AddBuilderButton } from './AddBuilderButton'
import { BuilderCard } from './BuilderCard'
import { BuildersGallery } from './BuildersGallery'
import { TruncatedText } from '@/components/ui/TruncatedText'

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
  const { t: tc } = useTranslation('common')
  const { data, isPending, isError, isFetching, refetch } = useBuilders()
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
    <section
      aria-labelledby="builders-title"
      className="@container flex flex-col gap-3"
    >
      <div className="flex h-9 items-center gap-2">
        <CardTitle className="flex items-center gap-2">
          <HammerGlassIcon aria-hidden="true" className="size-4" />
          <h2 id="builders-title">{t('builders.title')}</h2>
          <Badge
            variant="muted"
            aria-label={t('builders.countLabel', { count: builders.length })}
          >
            {builders.length}
          </Badge>
          <InfoTip label={t('builders.tipLabel')}>
            <span className="block">{t('builders.tip')}</span>
            <span className="mt-1 block">{t('builders.add.explainer')}</span>
          </InfoTip>
        </CardTitle>
        <span className="ml-auto">
          {/* The empty state carries its own call to action, so one primary stays. */}
          {builders.length > 0 || isError ? (
            <AddBuilderButton onOpen={() => setOpen(true)} />
          ) : null}
        </span>
      </div>
      {isError && builders.length === 0 ? (
        <div className="flex h-24 items-center gap-3 rounded-(--glinr-radius-card) bg-muted/30 px-4 text-sm text-muted-foreground">
          <TruncatedText
            as="span"
            text={t('builders.loadFailed')}
            className="min-w-0 flex-1 truncate"
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={isFetching}
            onClick={() => void refetch()}
          >
            {tc('actions.retry')}
          </Button>
        </div>
      ) : (
        <BuildersGallery
          builders={builders}
          onAdd={() => setOpen(true)}
          loading={isPending}
          renderCard={(b) => <BuilderCard key={b.id} builder={b} />}
        />
      )}
      {loaded || open ? (
        <Suspense fallback={null}>
          <AddBuilderDialog open={open} onOpenChange={setOpen} />
        </Suspense>
      ) : null}
    </section>
  )
}
