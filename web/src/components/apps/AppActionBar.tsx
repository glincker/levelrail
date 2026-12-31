import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CodeGlassIcon,
  CopyGlassIcon,
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  LinkGlassIcon,
  PauseGlassIcon,
  PinGlassIcon,
  PinGlassOutlineIcon,
  PlayGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { ActionMenu } from '@/components/kit'
import { AppAccessDetailsDialog } from '../templates/AppAccessDetails'
import { hasTemplateAccess } from '../templates/templateAccess'
import { toast } from '@/components/ui/toast'
import { Button, buttonVariants } from '@/components/ui/button'
import { useIsStaticSite } from '../../queries/staticSites'
import { CloneAppDialog } from '../CloneAppDialog'
import { DeleteAppDialog } from '../DeleteAppDialog'
import { LazyPromoteAppDialog } from '../LazyPromoteAppDialog'
import { useOverviewActions } from '../overview/useOverviewActions'
import { useAppUrl } from '../overview/useAppUrl'
import { appPagePath } from '../../lib/appPins'
import { usePinnedPages } from '../../hooks/usePinnedPages'
import { useAppInMaintenance } from '../../hooks/useAppInMaintenance'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type { DeployTab } from '../overview/DeploySheet'
import type { AppDetail } from '../../types/appDetail'
import {
  useAppAsleep,
  useAppSleepActions,
  useAppWakeHold,
} from '../../queries/appSleep'
import { useGitSource } from '../../queries/gitSources'
import { DeployLinkDialog } from '../newapp/DeployLinkDialog'
import { CopyAsCommand } from '../CopyAsCommand'
import { useIacExportDialog } from '../useIacExportDialog'
import { IacImportPreview } from '../IacImportPreview'
import { ExportToGitDialog } from './ExportToGitDialog'
import { RenameAppDialog } from './RenameAppDialog'
import { useCopyAgentContext } from '@/hooks/useCopyAgentContext'
import { downloadAppCompose } from '../../queries/appCompose'
import { downloadApiCollection } from '../../queries/apiCollection'
import PublishDialog from '../tunnelPublish/PublishDialog'
import { usePublishLockMenuItem } from '../usePublishLockMenuItem'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

// One primary action, Restart beside it, everything else behind the overflow
// menu so Delete never carries the same visual weight as Deploy.
export function AppActionBar({
  app,
  onDeploy,
}: {
  app: AppDetail
  onDeploy: (tab: DeployTab) => void
}) {
  const { t } = useTranslation('common')
  const url = useAppUrl(app)
  const actions = useOverviewActions(app, url)
  const { t: tpin } = useTranslation('appPins')
  const pins = usePinnedPages()
  const pinned = pins.isPinned(appPagePath(app.name))
  const isStatic = useIsStaticSite(app.name)
  const asleep = useAppAsleep(app.name)
  const { wake } = useAppSleepActions(app.name)
  const wakeHold = useAppWakeHold(app.name)
  // Only an administrator's start ends this hold, so Start stays reachable.
  const startEndsHold = wakeHold?.code === 'changes_pending'
  const [promoteOpen, setPromoteOpen] = useState(false)
  const [publishOpen, setPublishOpen] = useState(false)
  const { t: tp } = useTranslation('tunnelPublish')
  const [cloneOpen, setCloneOpen] = useState(false)
  const [renameOpen, setRenameOpen] = useState(false)
  const { t: th } = useTranslation('hostFixes')
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [linkOpen, setLinkOpen] = useState(false)
  const [accessOpen, setAccessOpen] = useState(false)
  const { t: tt } = useTranslation('templates')
  const gitSource = useGitSource(app.name).data
  const { t: tn } = useTranslation('newApp')
  const { t: tm } = useTranslation('maintenance')
  const inMaintenance = useAppInMaintenance(app.name)
  const { t: ts } = useTranslation('settingsIac')
  const publishLockItem = usePublishLockMenuItem(app.name)
  const agentContext = useCopyAgentContext(app.name)
  const { t: to } = useTranslation('appOverview')
  const exportDialog = useIacExportDialog('app', app.name)
  const [importOpen, setImportOpen] = useState(false)
  const [gitExportOpen, setGitExportOpen] = useState(false)
  const { t: tg } = useTranslation('gitWriteback')
  const { t: tc } = useTranslation('appCompose')
  const downloadCompose = () => {
    downloadAppCompose(app.name)
      .then(() => toast.add({ title: tc('done'), description: tc('hint') }))
      .catch((e: Error) =>
        toast.add({
          title: tc('failed'),
          description: e.message,
          type: 'error',
        }),
      )
  }
  const { t: ta } = useTranslation('apiCollection')
  const downloadCollection = () => {
    downloadApiCollection(app.name, url || 'http://localhost:8080')
      .then(({ count, truncated }) =>
        toast.add({
          title: ta('done', { count }),
          description: ta(truncated ? 'truncated' : 'hint'),
        }),
      )
      .catch((e: Error) =>
        toast.add({
          title: ta('failed'),
          description: e.message,
          type: 'error',
        }),
      )
  }
  const deployButton = (
    <Button
      size="sm"
      onClick={() => {
        onDeploy('existing-image')
      }}
    >
      <RocketGlassIcon size="1.4em" aria-hidden="true" />
      {t('appActions.deploy', { defaultValue: 'Deploy' })}
    </Button>
  )

  return (
    <>
      {inMaintenance ? (
        <Tooltip>
          <TooltipTrigger render={deployButton} />
          <TooltipContent>{tm('deployNotice.tooltip')}</TooltipContent>
        </Tooltip>
      ) : (
        deployButton
      )}
      {asleep && !isStatic ? (
        <Button
          size="sm"
          variant="outline"
          disabled={wake.isPending || wakeHold !== undefined}
          onClick={() => {
            wake.mutate(undefined, {
              onError: (e) => toast.add({ title: e.message, type: 'error' }),
            })
          }}
        >
          <PlayGlassIcon size="1.4em" aria-hidden="true" />
          {t('appActions.wake', { defaultValue: 'Wake now' })}
        </Button>
      ) : null}
      {isStatic ? (
        <Link
          to="/pages/$name"
          params={{ name: app.name }}
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('appActions.manageInPages')}
        </Link>
      ) : (
        <Button
          size="sm"
          variant="outline"
          disabled={actions.restarting}
          onClick={actions.restart}
        >
          {actions.restarting || actions.slowRestart ? (
            <LevelrailLoader size="row" decorative />
          ) : (
            <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
          )}
          <span className="max-md:sr-only">{actions.restartLabel}</span>
        </Button>
      )}
      {actions.confirmDialog}
      <CopyAsCommand
        subject={app.name}
        actions={[
          ...(isStatic
            ? []
            : ([
                { kind: 'app.restart', app: app.name },
                {
                  kind: app.suspended ? 'app.start' : 'app.stop',
                  app: app.name,
                },
              ] as const)),
          { kind: 'app.scale', app: app.name, replicas: app.replicas },
          { kind: 'app.rollback', app: app.name },
        ]}
      />
      <ActionMenu
        trigger={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t('appActions.more', {
              defaultValue: 'More actions',
            })}
          >
            <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        }
        items={[
          ...(url
            ? [
                {
                  id: 'open-app',
                  label: tpin('open'),
                  icon: <ExternalLinkGlassIcon size="1.4em" />,
                  onSelect: actions.openApp,
                },
                {
                  id: 'copy-url',
                  label: tpin('copyUrl'),
                  icon: <LinkGlassIcon size="1.4em" />,
                  onSelect: actions.copyUrl,
                },
              ]
            : []),
          {
            id: 'pin',
            label: tpin(pinned ? 'unpin' : 'pin'),
            icon: pinned ? (
              <PinGlassIcon size="1.4em" />
            ) : (
              <PinGlassOutlineIcon size="1.4em" />
            ),
            onSelect: () => pins.toggle(appPagePath(app.name), app.name),
          },
          {
            id: 'redeploy',
            label: actions.redeploying
              ? t('appActions.redeploying', { defaultValue: 'Redeploying...' })
              : t('appActions.redeploy', { defaultValue: 'Redeploy current' }),
            icon: <RocketGlassIcon size="1.4em" />,
            disabled: actions.redeploying,
            onSelect: actions.redeploy,
          },
          ...(isStatic || (asleep && !startEndsHold)
            ? []
            : [
                {
                  id: 'toggle',
                  label: app.suspended
                    ? t('appActions.start', { defaultValue: 'Start' })
                    : actions.stopping
                      ? t('appPower.stopping')
                      : t('appActions.stop', { defaultValue: 'Stop' }),
                  icon: app.suspended ? (
                    <PlayGlassIcon size="1.4em" />
                  ) : (
                    <PauseGlassIcon size="1.4em" />
                  ),
                  disabled: actions.togglingRunning,
                  onSelect: actions.toggleRunning,
                },
              ]),
          ...(isStatic
            ? []
            : [
                {
                  id: 'publish-tunnel',
                  label: tp('menu'),
                  icon: <GlobeGlassIcon size="1.4em" />,
                  onSelect: () => {
                    setPublishOpen(true)
                  },
                },
              ]),
          {
            id: 'promote',
            label: t('appActions.promote', { defaultValue: 'Promote...' }),
            icon: <RocketGlassIcon size="1.4em" />,
            onSelect: () => {
              setPromoteOpen(true)
            },
          },
          {
            id: 'clone',
            label: t('appActions.clone', { defaultValue: 'Clone...' }),
            icon: <CopyGlassIcon size="1.4em" />,
            onSelect: () => {
              setCloneOpen(true)
            },
          },
          {
            id: 'rename',
            label: th('rename.open'),
            icon: <CopyGlassIcon size="1.4em" />,
            onSelect: () => {
              setRenameOpen(true)
            },
          },
          ...(hasTemplateAccess(app)
            ? [
                {
                  id: 'access-details',
                  label: tt('access.open'),
                  icon: <KeyGlassIcon size="1.4em" />,
                  onSelect: () => {
                    setAccessOpen(true)
                  },
                },
              ]
            : []),
          ...(gitSource
            ? [
                {
                  id: 'deploy-link',
                  label: tn('deployLinkDialog.action'),
                  icon: <LinkGlassIcon size="1.4em" />,
                  onSelect: () => {
                    setLinkOpen(true)
                  },
                },
              ]
            : []),
          ...(publishLockItem ? [publishLockItem] : []),
          {
            id: 'agent-context',
            label: to('agentContext.copy'),
            icon: <CopyGlassIcon size="1.4em" />,
            disabled: agentContext.pending,
            onSelect: agentContext.copy,
          },
          {
            id: 'export-code',
            label: ts('iacExport.button'),
            icon: <CodeGlassIcon size="1.4em" />,
            onSelect: exportDialog.open,
          },
          ...(isStatic
            ? []
            : [
                {
                  id: 'export-compose',
                  label: tc('menu'),
                  icon: <CodeGlassIcon size="1.4em" />,
                  onSelect: downloadCompose,
                },
              ]),
          {
            id: 'api-collection',
            label: ta('menu'),
            icon: <CodeGlassIcon size="1.4em" />,
            onSelect: downloadCollection,
          },
          {
            id: 'export-git',
            label: tg('export.action'),
            icon: <CodeGlassIcon size="1.4em" />,
            onSelect: () => {
              setGitExportOpen(true)
            },
          },
          {
            id: 'import-yaml',
            label: ts('iacImport.button'),
            icon: <UploadGlassIcon size="1.4em" />,
            onSelect: () => {
              setImportOpen(true)
            },
          },
          {
            id: 'delete',
            label: t('appActions.delete', { defaultValue: 'Delete...' }),
            icon: <TrashGlassIcon size="1.4em" />,
            tone: 'danger',
            onSelect: () => {
              setDeleteOpen(true)
            },
          },
        ]}
      />
      {publishOpen ? (
        <PublishDialog
          app={app.name}
          domains={app.domains}
          onClose={() => setPublishOpen(false)}
        />
      ) : null}
      {exportDialog.element}
      {gitExportOpen ? (
        <ExportToGitDialog
          app={app.name}
          repoUrl={gitSource?.repo_url}
          open
          onOpenChange={setGitExportOpen}
        />
      ) : null}
      <IacImportPreview
        name={app.name}
        control={{ open: importOpen, onOpenChange: setImportOpen }}
      />
      <LazyPromoteAppDialog
        appName={app.name}
        projectId={app.project_id}
        control={{
          open: promoteOpen,
          onOpenChange: setPromoteOpen,
          hideTrigger: true,
        }}
      />
      {renameOpen ? (
        <RenameAppDialog appName={app.name} open onOpenChange={setRenameOpen} />
      ) : null}
      <CloneAppDialog
        name={app.name}
        control={{
          open: cloneOpen,
          onOpenChange: setCloneOpen,
          hideTrigger: true,
        }}
      />
      <AppAccessDetailsDialog
        app={app}
        open={accessOpen}
        onOpenChange={setAccessOpen}
      />
      {linkOpen && gitSource ? (
        <DeployLinkDialog
          open
          onOpenChange={setLinkOpen}
          repo={gitSource.repo_url}
          branch={gitSource.branch}
          name={app.name}
        />
      ) : null}
      <DeleteAppDialog
        name={app.name}
        control={{
          open: deleteOpen,
          onOpenChange: setDeleteOpen,
          hideTrigger: true,
        }}
      />
    </>
  )
}
