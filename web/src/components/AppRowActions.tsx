import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from '@tanstack/react-router'
import {
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  PauseGlassIcon,
  PlayGlassIcon,
  RestoreGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
  TerminalGlassIcon,
  Undo2GlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { useRedeployApp } from '../hooks/useRedeployApp'
import { useRestartApp, useStartApp, useStopApp } from '../queries/apps'
import PublishDialog from './tunnelPublish/PublishDialog'
import { useDomainUrl } from './overview/useAppUrl'
import type { AppListEntry } from '../types/appDetail'

// Reuses the bulk review dialog: dry run first, then a typed confirmation.
const RollbackDialog = lazy(() =>
  import('./apps/BulkActionsBar').then((m) => ({ default: m.BulkDialog })),
)

export function AppRowActions({ app }: { app: AppListEntry }) {
  const { t } = useTranslation('appRows')
  const navigate = useNavigate()
  const [confirmStop, setConfirmStop] = useState(false)
  const [publishOpen, setPublishOpen] = useState(false)
  const [rollbackNames, setRollbackNames] = useState<string[] | null>(null)
  const { t: tp } = useTranslation('tunnelPublish')
  const restartApp = useRestartApp()
  const stopApp = useStopApp()
  const startApp = useStartApp()
  const { redeploy } = useRedeployApp(app.name, app.image, {
    onViewApp: () => {
      void navigate({ to: '/apps/$name/overview', params: { name: app.name } })
    },
  })
  const domain = app.domains?.[0]
  const domainUrl = useDomainUrl(Boolean(domain))

  function run(
    mutate: typeof restartApp.mutate,
    message: string,
    after?: () => void,
  ) {
    mutate(app.name, {
      onSuccess: () => {
        toast.add({ title: message, type: 'success' })
        after?.()
      },
      onError: (error) => {
        toast.add({ title: error.message, type: 'error' })
        after?.()
      },
    })
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="relative z-10 justify-self-end"
              aria-label={t('rowActions.trigger', { name: app.name })}
            />
          }
        >
          <EllipsisGlassIcon size="1.4em" />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem
            onClick={() =>
              run(
                restartApp.mutate,
                t('rowActions.restarting', { name: app.name }),
              )
            }
          >
            <RotateCwGlassIcon size="1.4em" />
            {t('rowActions.restart')}
          </DropdownMenuItem>
          {app.suspended ? (
            <DropdownMenuItem
              onClick={() =>
                run(
                  startApp.mutate,
                  t('rowActions.starting', { name: app.name }),
                )
              }
            >
              <PlayGlassIcon size="1.4em" />
              {t('rowActions.start')}
            </DropdownMenuItem>
          ) : (
            <DropdownMenuItem onClick={() => setConfirmStop(true)}>
              <PauseGlassIcon size="1.4em" />
              {t('rowActions.stop')}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onClick={redeploy}>
            <RocketGlassIcon size="1.4em" />
            {t('rowActions.redeploy')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setRollbackNames([app.name])}>
            <Undo2GlassIcon size="1.4em" />
            {t('rowActions.rollback')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setPublishOpen(true)}>
            <GlobeGlassIcon size="1.4em" />
            {tp('menu')}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem
            render={<Link to="/apps/$name/logs" params={{ name: app.name }} />}
          >
            <TerminalGlassIcon size="1.4em" />
            {t('rowActions.viewLogs')}
          </DropdownMenuItem>
          <DropdownMenuItem
            render={
              <Link to="/apps/$name/deploys" params={{ name: app.name }} />
            }
          >
            <RestoreGlassIcon size="1.4em" />
            {t('rowActions.viewDeploys')}
          </DropdownMenuItem>
          {domain ? (
            <DropdownMenuLinkItem
              href={domainUrl(domain)}
              target="_blank"
              rel="noreferrer"
            >
              <ExternalLinkGlassIcon size="1.4em" />
              {t('rowActions.openDomain')}
            </DropdownMenuLinkItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      {rollbackNames ? (
        <Suspense fallback={null}>
          <RollbackDialog
            action="rollback"
            value=""
            names={rollbackNames}
            onClose={() => setRollbackNames(null)}
          />
        </Suspense>
      ) : null}
      {publishOpen ? (
        <PublishDialog
          app={app.name}
          domains={app.domains}
          onClose={() => setPublishOpen(false)}
        />
      ) : null}
      <ModalShell
        open={confirmStop}
        onOpenChange={setConfirmStop}
        size="sm"
        focusBody
      >
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>
              {t('rowActions.stopTitle', { name: app.name })}
            </DialogTitle>
            <DialogDescription>
              {t('rowActions.stopDescription')}
            </DialogDescription>
          </ModalHeader>
          <ModalFooter>
            <Button variant="outline" onClick={() => setConfirmStop(false)}>
              {t('rowActions.cancel')}
            </Button>
            <Button
              variant="destructive"
              disabled={stopApp.isPending}
              onClick={() =>
                run(
                  stopApp.mutate,
                  t('rowActions.stopping', { name: app.name }),
                  () => setConfirmStop(false),
                )
              }
            >
              {t('rowActions.stopApp')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
