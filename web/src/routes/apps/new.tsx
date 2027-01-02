import { Summary } from '@/components/ui/summary'
import { lazy, Suspense, useCallback, useMemo, useState } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { LazyRouteErrorFallback } from '../../components/LazyRouteErrorFallback'
import { NewAppAside } from '../../components/newapp/NewAppAside'
import { NewAppWizard } from '../../components/newapp/NewAppWizard'
import {
  DeployLinkForm,
  DeployLinkNotice,
} from '../../components/newapp/DeployLinkForm'
import { DeployLinkDialog } from '../../components/newapp/DeployLinkDialog'
import { NodeTargetChip } from '../../components/NodeTargetChip'
import { useNodeParam } from '../../hooks/useNodeParam'
import { useDeployLinkPrefill } from '../../hooks/useDeployLinkPrefill'
import { stringifySearch } from '../../lib/utils'
import {
  applyNewAppView,
  parseNewAppView,
  type SetNewAppView,
} from '../../lib/newAppView'
import {
  NewAppReleaseProvider,
  useNewAppGuard,
} from '../../hooks/useNewAppGuard'

const DeployButtonBuilder = lazy(
  () => import('../../components/newapp/DeployButtonBuilder'),
)

const DeployTemplateCard = lazy(
  () => import('../../components/newapp/DeployTemplateCard'),
)

const BulkRepoImportDialog = lazy(
  () => import('../../components/newapp/BulkRepoImportDialog'),
)

type NewAppSearch = Record<string, string>

export const Route = createFileRoute('/apps/new')({
  validateSearch: (search: Record<string, unknown>): NewAppSearch =>
    stringifySearch(search),
  component: NewAppPage,
  // A crash in the wizard keeps the app shell; the fallback offers reload and report.
  errorComponent: LazyRouteErrorFallback,
})

function NewAppPage() {
  const { t } = useTranslation('newApp')
  const search = Route.useSearch()
  const prefill = useDeployLinkPrefill(search)
  const target = useNodeParam(search.node)
  const navigate = useNavigate({ from: '/apps/new' })
  const searchKey = JSON.stringify(search)
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const view = useMemo(() => parseNewAppView(search), [searchKey])
  const setView = useCallback<SetNewAppView>(
    (patch, opts) => {
      void navigate({
        search: (prev) => applyNewAppView(prev, patch),
        replace: opts?.replace ?? false,
        resetScroll: false,
      })
    },
    [navigate],
  )
  const [linkOpen, setLinkOpen] = useState(false)
  const [bulkOpen, setBulkOpen] = useState(false)
  const [slot, setSlot] = useState<HTMLDivElement | null>(null)
  const guard = useNewAppGuard()

  if (prefill.active && prefill.template !== undefined) {
    return (
      <PageTemplate title={t('title')} description={t('description')}>
        <div className="mx-auto w-full max-w-3xl space-y-3">
          <DeployLinkNotice prefill={prefill} />
          <Suspense fallback={null}>
            <DeployTemplateCard id={prefill.template} />
          </Suspense>
        </div>
      </PageTemplate>
    )
  }
  if (prefill.active && prefill.image !== undefined) {
    return (
      <PageTemplate title={t('title')} description={t('description')}>
        <DeployLinkForm prefill={prefill} />
      </PageTemplate>
    )
  }
  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      aside={
        prefill.active ? undefined : (
          <>
            <NewAppAside setSlot={setSlot} />
            <div>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setLinkOpen(true)
                }}
              >
                <LinkGlassIcon size="1.4em" aria-hidden />
                {t('deployLinkDialog.action')}
              </Button>
            </div>
            <div>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setBulkOpen(true)
                }}
              >
                {t('bulk.action')}
              </Button>
            </div>
            <details className="group w-full">
              <Summary className="inline-flex min-h-8 items-center text-sm font-medium text-muted-foreground hover:text-foreground">
                {t('deployButton.title')}
              </Summary>
              <div className="pt-3">
                <Suspense fallback={null}>
                  <DeployButtonBuilder />
                </Suspense>
              </div>
            </details>
          </>
        )
      }
      asideLabel={t('aside.label')}
    >
      {prefill.active ? (
        <div className="mx-auto w-full max-w-3xl space-y-3">
          <DeployLinkNotice prefill={prefill} />
          <p className="text-sm text-muted-foreground">
            {t('deployLink.missingImage')}
          </p>
        </div>
      ) : null}
      <NodeTargetChip target={target} />
      <NewAppReleaseProvider value={guard.release}>
        <div onChangeCapture={guard.markDirty}>
          <NewAppWizard
            connectSlot={slot}
            nodeId={target.status === 'ready' ? target.node.id : undefined}
            placementPending={target.status === 'loading'}
            {...(prefill.active ? {} : { view, onView: setView })}
          />
        </div>
      </NewAppReleaseProvider>
      {guard.node}
      {linkOpen && !prefill.active ? (
        <DeployLinkDialog open onOpenChange={setLinkOpen} />
      ) : null}
      {bulkOpen ? (
        <Suspense fallback={null}>
          <BulkRepoImportDialog onOpenChange={setBulkOpen} />
        </Suspense>
      ) : null}
    </PageTemplate>
  )
}
