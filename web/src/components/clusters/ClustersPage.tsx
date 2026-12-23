import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BoxesGlassIcon, PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { HelpLink } from '@/components/HelpLink'
import { PageBanner } from '@/components/PageBanner'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { isClustersOff, useClusters } from '../../queries/clusters'
import { ClusterOrbit } from './ClusterOrbit'
import { ClusterRow } from './ClusterRow'
import { ConnectClusterForm } from './ConnectClusterForm'
import type { ConnectMode } from './ConnectGuide'

// Same wrapper as the Servers page so both tabs share one left edge.
const PAGE_WRAPPER =
  '@container mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)'

// null is closed, 'choose' opens on the chooser, a mode skips straight to its form.
type Wizard = null | 'choose' | ConnectMode

export function ClustersPage() {
  const { t } = useTranslation('clusters')
  const { data, isPending, isError, error, refetch } = useClusters()
  const [wizard, setWizard] = useState<Wizard>(null)
  const off = isError && isClustersOff(error)
  const empty = data?.length === 0

  const panelId = useId()
  const panelRef = useRef<HTMLElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)

  // An already open wizard keeps its typed input, so a second open is a no-op.
  const openWizard = (start: Wizard = 'choose') => {
    setWizard((prev) => prev ?? start)
  }
  const closeWizard = () => {
    setWizard(null)
    triggerRef.current?.focus()
  }
  const isOpen = wizard !== null
  useEffect(() => {
    if (isOpen) panelRef.current?.focus()
  }, [isOpen])

  const connectButton = (
    <Button
      ref={triggerRef}
      size="sm"
      disabled={isPending}
      aria-expanded={isOpen}
      aria-controls={panelId}
      onClick={() => {
        openWizard()
      }}
    >
      <PlusGlassIcon size="1.4em" aria-hidden="true" />
      {t('wizard.open')}
    </Button>
  )

  return (
    <div className={PAGE_WRAPPER}>
      <PageBanner
        icon={<BoxesGlassIcon size="1.4em" />}
        titleKey="clusters:title"
        descriptionKey="clusters:description"
        size="compact"
        action={off || isError ? null : connectButton}
      />
      {off ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<BoxesGlassIcon className="size-6" />}
          title={t('disabled.title')}
          description={t('disabled.description')}
        />
      ) : isPending ? (
        <TableSkeleton columnCount={4} />
      ) : isError ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-(--glinr-radius-card) bg-card p-3 text-sm shadow-(--glinr-elev-1)"
        >
          <span className="text-destructive">{t('loadFailed')}</span>
          <Button
            size="sm"
            variant="outline"
            className="ml-auto"
            onClick={() => {
              void refetch()
            }}
          >
            {t('retry')}
          </Button>
        </div>
      ) : (
        <>
          {wizard !== null ? (
            <section
              id={panelId}
              ref={panelRef}
              tabIndex={-1}
              aria-label={t('wizard.title')}
              className="relative outline-none rounded-(--glinr-radius-card) bg-card p-4 shadow-(--glinr-elev-1)"
            >
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className="absolute top-2 right-2"
                aria-label={t('wizard.close')}
                onClick={closeWizard}
              >
                <XGlassIcon size="1.4em" aria-hidden="true" />
              </Button>
              <ConnectClusterForm
                // Remounts when a scene rider preselects a path.
                key={wizard}
                existing={data.map((c) => c.name)}
                startWithGuide={wizard === 'choose'}
                initialMode={wizard === 'choose' ? undefined : wizard}
              />
            </section>
          ) : null}
          {empty && wizard === null ? (
            <section
              aria-label={t('empty.title')}
              className="grid grid-cols-[minmax(0,1fr)] items-center gap-4 @2xl:grid-cols-[minmax(0,16rem)_minmax(0,1fr)]"
            >
              <ClusterOrbit onPick={openWizard} />
              <div className="flex min-w-0 flex-col items-start gap-3">
                <h2 className="text-xl font-semibold">{t('empty.title')}</h2>
                <p className="max-w-prose text-sm text-muted-foreground">
                  {t('empty.description')}
                </p>
                <div className="flex flex-wrap items-center gap-3">
                  <Button
                    aria-expanded={isOpen}
                    aria-controls={panelId}
                    onClick={() => {
                      openWizard()
                    }}
                  >
                    {t('wizard.open')}
                  </Button>
                  <HelpLink
                    path="/kubernetes-clusters"
                    label={t('empty.learn')}
                    variant="inline"
                  />
                </div>
              </div>
            </section>
          ) : null}
          {empty ? null : (
            <ul aria-label={t('title')} className="flex flex-col gap-2">
              {data.map((c) => (
                <ClusterRow key={c.name} cluster={c} />
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  )
}
