import { useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  TagGlassIcon,
  CopyGlassIcon,
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  GitBranchGlassIcon,
  GlobeGlassIcon,
  PackageGlassIcon,
  PauseGlassIcon,
  PlayGlassIcon,
  RocketGlassIcon,
  RotateCwGlassIcon,
  TrashGlassIcon,
  UndoGlassIcon,
} from '@thesvg/ui-react'
import { ActionMenu, Kbd } from '@/components/kit'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AddTagDialog } from '../AddTagDialog'
import { CloneAppDialog } from '../CloneAppDialog'
import { DeleteAppDialog } from '../DeleteAppDialog'
import { LazyPromoteAppDialog } from '../LazyPromoteAppDialog'
import { SaveAsTemplateDialog } from '../SaveAsTemplateDialog'
import PublishDialog from '../tunnelPublish/PublishDialog'
import { usePublishLockMenuItem } from '../usePublishLockMenuItem'
import { useIsStaticSite } from '../../queries/staticSites'
import type { AppDetail } from '../../types/appDetail'
import type { DeployTab } from './DeploySheet'
import { useCopyAgentContext } from '@/hooks/useCopyAgentContext'
import { useOverviewActions } from './useOverviewActions'
import { useUrlReachability } from './useUrlReachability'
import type { HeroPrimary } from './heroPrimary'

export function HeroActions({
  app,
  url,
  onDeploy,
  primary = 'deploy',
  gitMissing = false,
}: {
  app: AppDetail
  url: string | null
  onDeploy: (tab: DeployTab) => void
  primary?: HeroPrimary
  gitMissing?: boolean
}) {
  const actions = useOverviewActions(app, url)
  const isStatic = useIsStaticSite(app.name)
  const navigate = useNavigate()
  // A static site has no container to restart; its primary is always a redeploy.
  const effectivePrimary =
    isStatic && primary === 'restart' ? 'deploy' : primary
  const [promoteOpen, setPromoteOpen] = useState(false)
  const [cloneOpen, setCloneOpen] = useState(false)
  const [saveAsTemplateOpen, setSaveAsTemplateOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [tagOpen, setTagOpen] = useState(false)
  const [publishOpen, setPublishOpen] = useState(false)
  const { t: tp } = useTranslation('tunnelPublish')
  const publishLockItem = usePublishLockMenuItem(app.name)
  const agentContext = useCopyAgentContext(app.name)
  const { t } = useTranslation('common')
  const { t: tOverview } = useTranslation('appOverview')
  const { reach } = useUrlReachability(app, url)

  return (
    <div className="flex max-w-full shrink-0 flex-wrap items-center gap-2">
      {gitMissing ? (
        <Link
          to="/apps/$name/source"
          params={{ name: app.name }}
          className={buttonVariants({ variant: 'outline', size: 'lg' })}
        >
          <GitBranchGlassIcon size="1.4em" aria-hidden="true" />
          {t('overview.connectGitSource')}
        </Link>
      ) : null}
      {url && (reach.state === 'down' || reach.state === 'local_only') ? (
        <Button
          variant="outline"
          size="lg"
          className="gap-2"
          title={tOverview(`status.reason.${reach.state}`)}
          onClick={actions.openApp}
        >
          <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
          <span className="max-sm:sr-only">{t('overviewHero.openApp')}</span>
          {isStatic ? null : (
            <span className="@max-3xl:hidden">
              <Kbd keys={['O']} />
            </span>
          )}
        </Button>
      ) : url ? (
        <a
          href={url}
          target="_blank"
          rel="noreferrer"
          title={
            reach.state === 'waiting_dns' || reach.state === 'unknown'
              ? tOverview(`status.reason.${reach.state}`)
              : undefined
          }
          className={cn(
            buttonVariants({ variant: 'outline', size: 'lg' }),
            'gap-2',
          )}
        >
          <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
          <span className="max-sm:sr-only">
            {reach.state === 'waiting_dns'
              ? tOverview('status.openAnyway')
              : t('overviewHero.openApp')}
          </span>
          {isStatic ? null : (
            <span className="@max-3xl:hidden">
              <Kbd keys={['O']} />
            </span>
          )}
        </a>
      ) : null}

      <div className="flex items-center">
        <Button
          size="lg"
          className="rounded-r-none"
          disabled={
            (effectivePrimary === 'restart' && actions.restarting) ||
            (effectivePrimary === 'retry' && actions.redeploying)
          }
          onClick={
            effectivePrimary === 'restart'
              ? actions.restart
              : effectivePrimary === 'retry'
                ? actions.redeploy
                : () => onDeploy('existing-image')
          }
        >
          {effectivePrimary === 'restart' ? (
            <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
          ) : (
            <RocketGlassIcon size="1.4em" aria-hidden="true" />
          )}
          {effectivePrimary === 'restart'
            ? actions.restartLabel
            : effectivePrimary === 'retry'
              ? t('overviewHero.retryDeploy')
              : t('overviewHero.deploy')}
        </Button>
        <ActionMenu
          trigger={
            <Button
              size="icon-lg"
              className="h-10 w-9 rounded-l-none border-l border-primary-foreground/25"
              aria-label={t('heroUi.moreDeploy')}
            >
              <ChevronDownGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
          }
          items={[
            {
              id: 'redeploy',
              label: actions.redeploying
                ? t('heroUi.redeploying')
                : t('heroUi.redeployCurrent'),
              icon: <RotateCwGlassIcon size="1.4em" />,
              disabled: actions.redeploying,
              onSelect: actions.redeploy,
            },
            ...(isStatic
              ? []
              : [
                  {
                    id: 'deploy-image',
                    label: t('heroUi.deployImage'),
                    icon: <RocketGlassIcon size="1.4em" />,
                    onSelect: () => onDeploy('existing-image'),
                  },
                  {
                    id: 'build-source',
                    label: t('heroUi.buildSource'),
                    icon: <GitBranchGlassIcon size="1.4em" />,
                    onSelect: () => onDeploy('build-from-source'),
                  },
                ]),
            {
              id: 'rollback',
              label: t('heroUi.rollback'),
              icon: <UndoGlassIcon size="1.4em" />,
              onSelect: actions.goToDeploys,
            },
          ]}
        />
      </div>

      <ActionMenu
        trigger={
          <Button
            variant="ghost"
            size="icon-lg"
            className="size-10"
            aria-label={t('heroUi.moreActions')}
          >
            <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        }
        items={[
          ...(isStatic
            ? [
                {
                  id: 'manage-pages',
                  label: t('appActions.manageInPages'),
                  icon: <ExternalLinkGlassIcon size="1.4em" />,
                  onSelect: () => {
                    void navigate({
                      to: '/pages/$name',
                      params: { name: app.name },
                    })
                  },
                },
              ]
            : [
                {
                  id: 'restart',
                  label: actions.restartLabel,
                  icon: <RotateCwGlassIcon size="1.4em" />,
                  disabled: actions.restarting,
                  onSelect: actions.restart,
                },
                {
                  id: 'toggle',
                  label: app.suspended
                    ? t('heroUi.start')
                    : actions.stopping
                      ? t('heroUi.stopping')
                      : t('heroUi.stop'),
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
                  onSelect: () => setPublishOpen(true),
                },
              ]),
          ...(publishLockItem ? [publishLockItem] : []),
          {
            id: 'agent-context',
            label: tOverview('agentContext.copy'),
            icon: <CopyGlassIcon size="1.4em" />,
            disabled: agentContext.pending,
            onSelect: agentContext.copy,
          },
          {
            id: 'copy-url',
            label: t('heroUi.copyUrl'),
            icon: <CopyGlassIcon size="1.4em" />,
            disabled: !url,
            onSelect: actions.copyUrl,
          },
          {
            id: 'add-tag',
            label: t('overviewHero.addTag'),
            icon: <TagGlassIcon size="1.4em" />,
            onSelect: () => setTagOpen(true),
          },
          {
            id: 'promote',
            label: t('heroUi.promote'),
            icon: <RocketGlassIcon size="1.4em" />,
            onSelect: () => setPromoteOpen(true),
          },
          {
            id: 'clone',
            label: t('heroUi.clone'),
            icon: <CopyGlassIcon size="1.4em" />,
            onSelect: () => setCloneOpen(true),
          },
          {
            id: 'save-as-template',
            label: t('heroUi.saveTemplate'),
            icon: <PackageGlassIcon size="1.4em" />,
            onSelect: () => setSaveAsTemplateOpen(true),
          },
          {
            id: 'delete',
            label: t('heroUi.delete'),
            icon: <TrashGlassIcon size="1.4em" />,
            tone: 'danger',
            onSelect: () => setDeleteOpen(true),
          },
        ]}
      />

      {actions.confirmDialog}
      {tagOpen ? (
        <AddTagDialog
          appName={app.name}
          open={tagOpen}
          onOpenChange={setTagOpen}
        />
      ) : null}
      <LazyPromoteAppDialog
        appName={app.name}
        projectId={app.project_id}
        control={{
          open: promoteOpen,
          onOpenChange: setPromoteOpen,
          hideTrigger: true,
        }}
      />
      <CloneAppDialog
        name={app.name}
        control={{
          open: cloneOpen,
          onOpenChange: setCloneOpen,
          hideTrigger: true,
        }}
      />
      {publishOpen ? (
        <PublishDialog
          app={app.name}
          domains={app.domains}
          onClose={() => setPublishOpen(false)}
        />
      ) : null}
      <SaveAsTemplateDialog
        appName={app.name}
        control={{
          open: saveAsTemplateOpen,
          onOpenChange: setSaveAsTemplateOpen,
          hideTrigger: true,
        }}
      />
      <DeleteAppDialog
        name={app.name}
        control={{
          open: deleteOpen,
          onOpenChange: setDeleteOpen,
          hideTrigger: true,
        }}
      />
    </div>
  )
}
