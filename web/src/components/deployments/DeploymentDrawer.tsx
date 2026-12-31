import { LoadError } from '@/components/LoadError'
import { useState, type ReactNode } from 'react'
import { AgentContextButton } from '../apps/AgentContextButton'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CommitGraphGlassIcon,
  ExternalLinkGlassIcon,
  GitBranchGlassIcon,
} from '@thesvg/ui-react'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Button } from '@/components/ui/button'
import { RelativeTime } from '@/components/kit'
import type { Deployment } from '../../types/deployment'
import {
  canRedeploy,
  durationLabel,
  hasNote,
  headline,
  isRollback,
  rollbackImage,
  shortId,
  shortSha,
  subtitle,
  triggerLabel,
} from '../../lib/deploymentPresentation'
import {
  deployLogsPath,
  deploymentLogTailOptions,
} from '../../queries/deployments'
import { appDetailQueryOptions } from '../../queries/apps'
import { RestoreBeforeDeploy } from './RestoreBeforeDeploy'
import { SchemaChangedMark } from '../deploy/RollbackDataSection'
import type { DeploymentActionKind } from '../../hooks/useDeploymentActions'
import { LazyPromoteAppDialog } from '../LazyPromoteAppDialog'
import { DeployPreviewThumb } from '../DeployPreviewThumb'
import { SupplyChainSection } from '../SupplyChainSection'
import { SecretScanSection } from '../SecretScanSection'
import { DrawerActions } from './DrawerActions'
import { DeploymentNote } from './DeploymentNote'
import { DeployNoteEditor } from './DeployNoteEditor'
import { DeployFailureActions } from '../DeployFailureActions'
import { DiagnosisFixes } from '../DiagnosisFixes'
import { PortFix } from '../deployDetail/PortFix'
import { detectPortMismatch } from '../../lib/portMismatch'
import { EnvPill, StatusCell } from './DeploymentRow'
import { ImageRefChip } from './ImageRefChip'
import { CodeBlock } from '@/components/ui/code-block'
import { FieldLabel } from '@/components/ui/typography'

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h3>
        <FieldLabel as="span">{title}</FieldLabel>
      </h3>
      {children}
    </section>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 text-sm">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 text-right break-words">{children}</dd>
    </div>
  )
}

function FailureCard({ d }: { d: Deployment }) {
  const { t } = useTranslation('deployDetail')
  const tail = useQuery(deploymentLogTailOptions(d.app, d.id))
  const step = d.steps?.failing_step
  const port = detectPortMismatch(
    d.error_summary ?? undefined,
    d.failure?.cause,
    tail.data?.join('\n'),
  )
  return (
    <Section title={t('drawer.whatWentWrong')}>
      <div className="flex flex-col gap-2 rounded-lg border border-tone-danger-border bg-tone-danger-soft p-3">
        {step && (
          <p className="text-sm font-medium text-tone-danger">
            {t('drawer.failedAtStep', { step })}
          </p>
        )}
        <p className="text-sm break-words">
          {d.error_summary ?? t('drawer.noErrorRecorded')}
        </p>
        {tail.data && tail.data.length > 0 && (
          <CodeBlock
            code={tail.data.join('\n')}
            label={t('drawer.lastLogLines')}
            maxHeight="sm"
          />
        )}
        {tail.isError && (
          <LoadError error={tail.error} onRetry={() => void tail.refetch()} />
        )}
        {d.failure && (
          <DeployFailureActions
            failure={d.failure}
            appName={d.app}
            image={canRedeploy(d) ? rollbackImage(d) : undefined}
            alwaysRetry
          />
        )}
        <DiagnosisFixes
          appName={d.app}
          deployId={d.id}
          hide={port && canRedeploy(d) ? ['WRONG_PORT'] : undefined}
        />
        <div className="flex flex-wrap gap-2">
          {port && canRedeploy(d) && (
            <PortFix
              appName={d.app}
              port={port.actual}
              image={rollbackImage(d)}
              rerunOf={d.id}
            />
          )}
          <AgentContextButton appName={d.app} />
          <Button
            variant="outline"
            size="sm"
            nativeButton={false}
            render={<Link {...deployLogsPath(d)} />}
          >
            {t('drawer.viewFullLogs')}
          </Button>
        </div>
      </div>
    </Section>
  )
}

function DrawerBody({
  d,
  now,
  onAction,
  onOpenDeployment,
}: {
  d: Deployment
  now: number
  onAction: (kind: DeploymentActionKind, d: Deployment) => void
  onOpenDeployment: (id: string) => void
}) {
  const { t } = useTranslation('deployDetail')
  const app = useQuery(appDetailQueryOptions(d.app))
  const [promoteOpen, setPromoteOpen] = useState(false)
  const projectId = app.data?.project_id
  const domains = app.data?.domains ?? []
  const rollback = isRollback(d)
  const sub = subtitle(d)
  return (
    <div className="flex flex-col gap-5 overflow-y-auto px-4 pb-6">
      <div className="flex flex-wrap items-center gap-2">
        <StatusCell d={d} now={now} />
        <EnvPill d={d} />
        {d.is_live && (
          <span className="text-xs font-medium text-tone-success">
            {t('drawer.live')}
          </span>
        )}
      </div>
      {hasNote(d) ? (
        <p>
          <DeploymentNote d={d} onOpen={onOpenDeployment} />
        </p>
      ) : (
        sub &&
        d.status !== 'failed' && (
          <p className="text-sm text-muted-foreground">{sub}</p>
        )
      )}
      <DrawerActions
        d={d}
        hasProject={Boolean(projectId)}
        onAction={onAction}
        onPromote={() => {
          setPromoteOpen(true)
        }}
      />
      <DeployNoteEditor d={d} />
      {d.status === 'failed' && <FailureCard d={d} />}
      <Section title={t('drawer.timing')}>
        <dl className="flex flex-col gap-1">
          <Row label={t('drawer.started')}>
            <RelativeTime at={d.started_at} live />
          </Row>
          {d.finished_at && (
            <Row label={t('drawer.finished')}>
              <RelativeTime at={d.finished_at} />
            </Row>
          )}
          <Row label={t('drawer.duration')}>
            {durationLabel(d, now) || t('drawer.notFinished')}
          </Row>
        </dl>
      </Section>
      <SchemaChangedMark appName={d.app} deployId={d.id} status={d.status} />
      <RestoreBeforeDeploy
        app={app.data}
        startedAt={d.started_at}
        status={d.status}
      />
      <Section title={t('drawer.source')}>
        <dl className="flex flex-col gap-1">
          <Row label={t('drawer.trigger')}>{triggerLabel(d.trigger)}</Row>
          {rollback && d.rollback_of && (
            <Row label={t('drawer.rollbackTo')}>
              <span className="font-mono">{shortId(d.rollback_of)}</span>
            </Row>
          )}
          {d.branch && (
            <Row label={t('drawer.branch')}>
              <span className="inline-flex items-center gap-1 font-mono">
                <GitBranchGlassIcon className="size-5" aria-hidden="true" />
                {d.branch}
              </span>
            </Row>
          )}
          {d.commit_sha && (
            <Row label={t('drawer.commit')}>
              <span className="inline-flex items-center gap-1 font-mono">
                <CommitGraphGlassIcon className="size-5" aria-hidden="true" />
                {d.commit_url ? (
                  <a
                    href={d.commit_url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center gap-1 underline underline-offset-2 hover:text-foreground"
                  >
                    {shortSha(d.commit_sha)}
                    <ExternalLinkGlassIcon
                      className="size-4"
                      aria-hidden="true"
                    />
                  </a>
                ) : (
                  shortSha(d.commit_sha)
                )}
              </span>
            </Row>
          )}
          {d.commit_message && (
            <Row label={t('drawer.message')}>
              <span className="block max-h-40 overflow-y-auto text-left whitespace-pre-wrap">
                {d.commit_message}
              </span>
            </Row>
          )}
          {d.author && <Row label={t('drawer.author')}>{d.author}</Row>}
          {d.pr_number !== null && (
            <Row label={t('drawer.pullRequest')}>#{d.pr_number}</Row>
          )}
          <Row label={t('drawer.app')}>
            <Link
              to="/apps/$name/overview"
              params={{ name: d.app }}
              className="underline-offset-4 hover:underline"
            >
              {d.app}
            </Link>
          </Row>
        </dl>
      </Section>
      <Section title={t('drawer.image')}>
        <ImageRefChip d={d} />
      </Section>
      <Section title={t('drawer.domains')}>
        {domains.length > 0 ? (
          <ul className="flex flex-col gap-0.5 font-mono text-sm">
            {domains.map((dom) => (
              <li key={dom}>{dom}</li>
            ))}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">
            {app.isPending ? t('drawer.loadingDomains') : t('drawer.noDomains')}
          </p>
        )}
      </Section>
      <Section title={t('drawer.preview')}>
        <DeployPreviewThumb
          appName={d.app}
          deploymentId={d.id}
          imageUrl={d.preview_image_url ?? undefined}
          canRecapture={d.is_live}
          size="md"
          className="w-full"
        />
      </Section>
      <Section title={t('drawer.supplyChain')}>
        <SupplyChainSection
          appName={d.app}
          deploymentId={d.id}
          sbomPackages={d.sbom_packages}
        />
      </Section>
      <SecretScanSection appName={d.app} deploymentId={d.id} />
      {d.status !== 'failed' && (
        <Button
          variant="link"
          size="sm"
          className="self-start px-0"
          nativeButton={false}
          render={<Link {...deployLogsPath(d)} />}
        >
          {t('drawer.viewFullLogs')}
        </Button>
      )}
      {projectId && (
        <LazyPromoteAppDialog
          appName={d.app}
          projectId={projectId}
          control={{
            open: promoteOpen,
            onOpenChange: setPromoteOpen,
            hideTrigger: true,
          }}
        />
      )}
    </div>
  )
}

export interface DeploymentDrawerProps {
  id: string
  deployment: Deployment | undefined
  searching: boolean
  now: number
  onClose: () => void
  onAction: (kind: DeploymentActionKind, d: Deployment) => void
  onOpenDeployment: (id: string) => void
}

export function DeploymentDrawer({
  id,
  deployment,
  searching,
  now,
  onClose,
  onAction,
  onOpenDeployment,
}: DeploymentDrawerProps) {
  const { t } = useTranslation('deploys')
  return (
    <Sheet
      open={id !== ''}
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
    >
      <SheetContent
        className="w-full data-[side=right]:sm:max-w-xl"
        data-deployment-drawer
      >
        <SheetHeader className="pr-12">
          <SheetTitle className="break-words">
            {deployment ? headline(deployment) : t('page.drawerFallbackTitle')}
          </SheetTitle>
          <SheetDescription>
            {deployment
              ? t('page.drawerDescription', {
                  app: deployment.app,
                  id: shortId(deployment.id),
                })
              : searching
                ? t('page.drawerSearching')
                : t('page.drawerNotFoundTitle')}
          </SheetDescription>
        </SheetHeader>
        {deployment ? (
          <DrawerBody
            key={deployment.id}
            d={deployment}
            now={now}
            onAction={onAction}
            onOpenDeployment={onOpenDeployment}
          />
        ) : (
          !searching && (
            <p className="px-4 text-sm text-muted-foreground">
              {t('page.drawerNotFound')}
            </p>
          )
        )}
      </SheetContent>
    </Sheet>
  )
}
