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
  UndoGlassIcon,
  StarGlassIcon,
} from '@thesvg/ui-react'
import { usePinnedPages } from '@/hooks/usePinnedPages'
import { appPagePath } from '@/lib/appPins'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useRedeployApp } from '../hooks/useRedeployApp'
import { useAppPower } from './apps/useAppPower'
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
  const [publishOpen, setPublishOpen] = useState(false)
  const [rollbackNames, setRollbackNames] = useState<string[] | null>(null)
  const { t: tp } = useTranslation('tunnelPublish')
  // Same confirm and progress as the app page, so the list explains restart and stop.
  const power = useAppPower(app)
  const { redeploy } = useRedeployApp(app.name, app.image, {
    onViewApp: () => {
      void navigate({ to: '/apps/$name/overview', params: { name: app.name } })
    },
  })
  const pins = usePinnedPages()
  const pinned = pins.isPinned(appPagePath(app.name))
  const domain = app.domains?.[0]
  const domainUrl = useDomainUrl(Boolean(domain))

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
          <DropdownMenuItem onClick={power.restart} disabled={power.restarting}>
            <RotateCwGlassIcon size="1.4em" />
            {t('rowActions.restart')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={power.toggleRunning}
            disabled={power.togglingRunning}
          >
            {app.suspended ? (
              <PlayGlassIcon size="1.4em" />
            ) : (
              <PauseGlassIcon size="1.4em" />
            )}
            {t(app.suspended ? 'rowActions.start' : 'rowActions.stop')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={redeploy}>
            <RocketGlassIcon size="1.4em" />
            {t('rowActions.redeploy')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setRollbackNames([app.name])}>
            <UndoGlassIcon size="1.4em" />
            {t('rowActions.rollback')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setPublishOpen(true)}>
            <GlobeGlassIcon size="1.4em" />
            {tp('menu')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              pins.toggle(appPagePath(app.name), app.name)
            }}
          >
            <StarGlassIcon size="1.4em" />
            {t(pinned ? 'rowActions.unpin' : 'rowActions.pin')}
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
      {power.confirmDialog}
    </>
  )
}
