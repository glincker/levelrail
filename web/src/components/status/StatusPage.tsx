import { Link } from '@tanstack/react-router'
import { cn } from '@/lib/utils'
import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  CircleAlertGlassIcon,
  InfoGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { PageBanner } from '@/components/PageBanner'
import { LazyStatusDiagram } from '@/components/banners/LazyPass3Diagrams'
import { toast } from '@/components/ui/toast'
import { useAttentionItems } from '@/queries/attention'
import { useRestartApp } from '@/queries/apps'
import { useTriggerDeploy } from '@/queries/deploys'
import {
  attentionClassOf,
  canonicalSilences,
  domainPath,
  silencedWithLegacy,
} from '@/lib/attention'
import type { AttentionItem } from '@/lib/attention'
import { formatAbsolute } from '@/lib/dateFormat'
import { StatusAdvisory } from '@/components/status/StatusAdvisory'
import { ItemFixAction } from '@/components/status/actions/ItemFixAction'
import { WebhookSecretHost } from '@/components/status/actions/RotateWebhookAction'
import { ResolvedLoginControls } from '@/components/attention/ResolvedLoginControls'
import { CopyFailureDetail } from '@/components/attention/CopyFailureDetail'
import { AttentionKindIcon } from '@/components/attention/AttentionKindIcon'
import { hasKindIcon } from '@/lib/attentionKindIcon'
import { CopyItemControls } from '@/components/attention/CopyItemControls'
import { useSnoozed } from '@/components/shell/snoozeStore'
import { SilenceMenu } from '@/components/attention/SilenceMenu'
import { useQueryClient } from '@tanstack/react-query'
import { DriftSection } from '@/components/drift/DriftSection'
import { driftQueryOptions } from '@/queries/drift'
import { IncidentsSection } from '@/components/incidents/IncidentsSection'
import { MonitorsSection } from '@/components/monitors/MonitorsSection'
import { SilencedSection } from '@/components/attention/SilencedSection'
import { AttentionHistory } from '@/components/attention/AttentionHistory'

function FailedDeployActions({
  app,
  image,
  lastGoodImage,
}: {
  app: string
  image: string
  lastGoodImage?: string
}) {
  const deploy = useTriggerDeploy(app)
  const { t } = useTranslation('attention')
  const run = (target: string, message: string) => {
    deploy.mutate(
      { image: target },
      {
        onSuccess: () => {
          toast.add({ title: message, type: 'success' })
        },
        onError: (err) => {
          toast.add({ title: err.message, type: 'error' })
        },
      },
    )
  }
  return (
    <div className="flex flex-wrap gap-2">
      <Button
        size="sm"
        variant="outline"
        disabled={deploy.isPending}
        onClick={() => run(image, t('statusPage.actions.redeploying', { app }))}
      >
        {t('statusPage.actions.redeploy')}
      </Button>
      {lastGoodImage ? (
        <Button
          size="sm"
          variant="outline"
          disabled={deploy.isPending}
          onClick={() =>
            run(lastGoodImage, t('statusPage.actions.rollingBack', { app }))
          }
        >
          {t('statusPage.actions.rollback')}
        </Button>
      ) : null}
      <Button
        size="sm"
        variant="outline"
        render={<Link to="/apps/$name/deploys" params={{ name: app }} />}
      >
        {t('statusPage.actions.deploys')}
      </Button>
    </div>
  )
}

function ItemActions({ item }: { item: AttentionItem }) {
  const restart = useRestartApp()
  const { t } = useTranslation('attention')
  const { t: td } = useTranslation('dashboard')
  const { target } = item

  if (item.id === 'disk') {
    return (
      <Button
        size="sm"
        variant="outline"
        render={<Link to="/storage" search={{ drawer: 'cleanup' }} />}
      >
        {td('problems.action.cleanup')}
      </Button>
    )
  }
  if (target.kind === 'app') {
    return (
      <div className="flex flex-wrap gap-2">
        {item.fix ? (
          <Button size="sm" render={<Link to={item.fix.to} />}>
            {item.fix.label}
          </Button>
        ) : null}
        <Button
          size="sm"
          variant="outline"
          disabled={restart.isPending}
          aria-label={t('statusPage.actions.restartLabel', {
            name: target.name,
          })}
          onClick={() => {
            restart.mutate(target.name, {
              onSuccess: () => {
                toast.add({
                  title: t('statusPage.actions.restarting', {
                    name: target.name,
                  }),
                  type: 'success',
                })
              },
              onError: (err) => {
                toast.add({ title: err.message, type: 'error' })
              },
            })
          }}
        >
          {restart.isPending
            ? t('statusPage.actions.restartingShort')
            : t('statusPage.actions.restart')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          aria-label={t('statusPage.actions.viewLogsFor', {
            name: target.name,
          })}
          render={<Link to="/apps/$name/logs" params={{ name: target.name }} />}
        >
          {t('statusPage.actions.viewLogs')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          aria-label={t('statusPage.actions.deploysFor', { name: target.name })}
          render={
            <Link to="/apps/$name/deploys" params={{ name: target.name }} />
          }
        >
          {t('statusPage.actions.deploys')}
        </Button>
      </div>
    )
  }
  if (target.kind === 'deploy') {
    return (
      <FailedDeployActions
        app={target.app}
        image={target.image}
        lastGoodImage={target.lastGoodImage}
      />
    )
  }
  if (target.kind === 'node') {
    return (
      <Button
        size="sm"
        variant="outline"
        aria-label={t('statusPage.actions.openNodeLabel', { id: target.id })}
        render={<Link to="/nodes/$id" params={{ id: target.id }} />}
      >
        {t('statusPage.actions.openNode')}
      </Button>
    )
  }
  if (item.device?.dismissKey && item.device.auditPath) {
    return (
      <ResolvedLoginControls
        dismissKey={item.device.dismissKey}
        auditPath={item.device.auditPath}
      />
    )
  }
  if (target.kind === 'path' && item.copy) {
    return (
      <CopyItemControls
        itemId={item.id}
        dismissKey={item.copy.dismissKey}
        to={target.to}
      />
    )
  }
  if (target.kind === 'path' && item.id.startsWith('node_reenroll:')) {
    return (
      <Button size="sm" variant="outline" render={<Link to={target.to} />}>
        {t('items.reenrollNode')}
      </Button>
    )
  }
  if (target.kind === 'path') {
    return (
      <Button size="sm" variant="outline" render={<Link to={target.to} />}>
        {t('items.openItem')}
      </Button>
    )
  }
  if (target.kind === 'route') {
    return (
      <Button size="sm" variant="outline" render={<Link to={target.to} />}>
        {item.id.startsWith('device:')
          ? t('items.openCliAccess')
          : t('items.openApprovals')}
      </Button>
    )
  }
  if (target.kind === 'domain') {
    return (
      <Button
        size="sm"
        variant="outline"
        render={<Link to={domainPath(target.name)} />}
      >
        {target.name
          ? t('items.openItem')
          : t('statusPage.actions.openDomains')}
      </Button>
    )
  }
  return (
    <Button
      size="sm"
      variant="outline"
      render={<Link to="/settings/system-status" />}
    >
      {t('statusPage.actions.openSystemStatus')}
    </Button>
  )
}

function SeverityIcon({
  severity,
  kind,
  className,
}: {
  severity: AttentionItem['severity']
  kind?: string
  className: string
}) {
  if (hasKindIcon(kind)) {
    return <AttentionKindIcon kind={kind} className={className} />
  }
  if (severity === 'critical') {
    return <CircleAlertGlassIcon className={className} aria-hidden="true" />
  }
  return severity === 'info' ? (
    <InfoGlassIcon className={className} aria-hidden="true" />
  ) : (
    <TriangleAlertGlassIcon className={className} aria-hidden="true" />
  )
}

// A warning message links here with ?item=, which only marks and scrolls to the row.
function linkedItem() {
  return new URLSearchParams(window.location.search).get('item')
}

function scrollToRow(row: HTMLLIElement | null) {
  row?.scrollIntoView?.({ block: 'center' })
}

function StatusRow({ item }: { item: AttentionItem }) {
  const { t } = useTranslation('attention')
  const linked = linkedItem() === item.id
  return (
    <li
      ref={linked ? scrollToRow : undefined}
      aria-current={linked ? 'true' : undefined}
      className={cn(
        'flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card p-3',
        linked && 'ring-2 ring-ring',
      )}
    >
      <div className="flex min-w-0 flex-1 items-start gap-2.5">
        <SeverityIcon
          severity={item.severity}
          kind={item.kind}
          className={cn(
            'size-6 shrink-0',
            item.severity === 'critical'
              ? 'text-destructive'
              : item.severity === 'info'
                ? 'text-muted-foreground'
                : 'text-tone-warning',
          )}
          aria-hidden="true"
        />
        <div className="min-w-0 flex-1">
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium">
            <span className="min-w-0 break-words">{item.title}</span>
            <Badge
              variant={item.severity === 'critical' ? 'destructive' : 'muted'}
            >
              {item.device
                ? t(`deviceLogin.state.${item.device.state}`)
                : t(`statusPage.severity.${item.severity}`)}
            </Badge>
          </p>
          <p className="text-xs break-words text-muted-foreground">
            {item.detail}
            {item.device?.requesterIp ? ` (${item.device.requesterIp})` : ''}
          </p>
          {item.copy ? (
            <CopyFailureDetail
              hint={item.copy.hint}
              technical={item.copy.technical}
            />
          ) : item.action ? (
            <p className="text-xs break-words text-muted-foreground">
              {item.action}
            </p>
          ) : null}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <ItemFixAction item={item} />
        <ItemActions item={item} />
        {item.severity === 'info' ? null : (
          <SilenceMenu
            issueKey={item.id}
            severity={item.severity}
            title={item.title}
          />
        )}
      </div>
    </li>
  )
}

export function StatusPage() {
  const {
    items: all,
    isLoading,
    incomplete,
    checkedAt,
    refresh,
  } = useAttentionItems()
  const queryClient = useQueryClient()
  const { t } = useTranslation('attention')
  const { t: td } = useTranslation('dashboard')
  const { isSnoozed: baseSnoozed, silences, now } = useSnoozed()
  const isSnoozed = silencedWithLegacy(all, baseSnoozed)
  const visible = all.filter((i) => !isSnoozed(i.id))
  const items = visible.filter((i) => attentionClassOf(i) !== 'recommendation')
  const advisory = visible.filter(
    (i) => attentionClassOf(i) === 'recommendation',
  )

  const healthy = !isLoading && !incomplete && items.length === 0
  const size = healthy ? 'hero' : 'compact'

  return (
    <PageTemplate
      title={t('statusPage.title')}
      banner={
        <PageBanner
          icon={<ActivityGlassIcon size="1.4em" />}
          titleKey="attention:statusPage.title"
          descriptionKey={
            healthy
              ? 'attention:statusPage.healthyDescription'
              : 'attention:statusPage.description'
          }
          illustration={<LazyStatusDiagram size={size} />}
          size={size}
        />
      }
    >
      {!isLoading && incomplete ? (
        <p role="alert" className="text-sm text-tone-warning">
          {td('strip.unchecked')}
        </p>
      ) : null}
      {checkedAt ? (
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>
            {td('statusCheck.checked', {
              time: formatAbsolute(new Date(checkedAt)),
            })}
          </span>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              refresh()
              void queryClient.invalidateQueries({
                queryKey: driftQueryOptions.queryKey,
              })
            }}
          >
            {td('statusCheck.refresh')}
          </Button>
        </div>
      ) : null}
      <WebhookSecretHost>
        {isLoading ? (
          <div
            role="status"
            aria-label={t('statusPage.loading', {
              defaultValue: 'Loading status',
            })}
            className="h-24 animate-pulse rounded-lg bg-muted motion-reduce:animate-none"
          />
        ) : items.length === 0 ? (
          incomplete ? null : (
            <p className="text-sm text-muted-foreground">
              {t('statusPage.nothingNeedsAttention')}
            </p>
          )
        ) : (
          <ul className="space-y-2">
            {items.map((item) => (
              <StatusRow key={item.id} item={item} />
            ))}
          </ul>
        )}
        <StatusAdvisory
          items={advisory}
          renderItem={(item) => <StatusRow key={item.id} item={item} />}
        />
      </WebhookSecretHost>
      <DriftSection />
      <AttentionHistory />
      <MonitorsSection />
      <IncidentsSection />
      <SilencedSection
        items={all}
        silences={canonicalSilences(all, silences)}
        now={now}
        isSnoozed={isSnoozed}
      />
    </PageTemplate>
  )
}
