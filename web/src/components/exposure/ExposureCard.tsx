import { Fragment, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  ChevronRightGlassIcon,
  GlobeGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { CardError, CardLoading } from '@/components/account/AccountCardStates'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DataListRow } from '@/components/ui/data-list-row'
import { InfoTip } from '@/components/ui/info-tip'
import { SectionCard } from '@/components/ui/section-card'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { toast } from '@/components/ui/toast'
import type {
  ExposureClass,
  ExposureFinding,
  ExposureSeverity,
} from '../../types/exposure'
import { useExposure, useRemoveRestriction } from '../../queries/exposure'
import { useHostFirewall } from '../../queries/hostFirewall'
import type { HostFirewallPublishedPort } from '../../types/hostFirewall'
import {
  hostFacts,
  portState,
  publishedRows,
} from '../hostfirewall/firewallState'
import { ExposureRestrictDialog } from './ExposureRestrictDialog'

const SEVERITY_VARIANT: Record<
  ExposureSeverity,
  'destructive' | 'warning' | 'muted' | 'default'
> = {
  high: 'destructive',
  medium: 'warning',
  low: 'default',
  info: 'muted',
}

const CLASS_VARIANT: Record<
  ExposureClass,
  'destructive' | 'warning' | 'success' | 'muted'
> = {
  exposed: 'destructive',
  unknown: 'warning',
  restricted: 'success',
  private: 'muted',
  loopback: 'muted',
}

const CLASS_TONE: Record<ExposureClass, GlassTileTone> = {
  exposed: 'danger',
  unknown: 'warning',
  restricted: 'success',
  private: 'muted',
  loopback: 'muted',
}

function HostBadge({
  port,
  managed,
}: {
  port: HostFirewallPublishedPort
  managed: boolean
}) {
  const { t } = useTranslation('settings')
  const state = portState(port, managed)
  return <Badge variant={state.variant}>{t(state.label)}</Badge>
}

// A port the firewall reports but the audit does not list.
function HostPortRow({
  port,
  managed,
}: {
  port: HostFirewallPublishedPort
  managed: boolean
}) {
  return (
    <DataListRow
      wrapStatus
      leading={
        <GlassTile tone="muted" size="sm">
          <GlobeGlassIcon />
        </GlassTile>
      }
      title={
        <span className="flex items-center gap-1.5">
          <span className="font-mono">{port.port}</span>
          <Badge variant={port.protocol === 'udp' ? 'info' : 'muted'}>
            {port.protocol.toUpperCase()}
          </Badge>
        </span>
      }
      subtitle={
        <>
          <span>
            {port.service ? `${port.app} / ${port.service}` : port.app}
          </span>
          {' · '}
          <span className="font-mono">{port.bind_address}</span>
        </>
      }
      status={<HostBadge port={port} managed={managed} />}
    />
  )
}

function FindingRow({
  finding,
  local,
  host,
  managed,
  open,
  onToggle,
}: {
  finding: ExposureFinding
  local: boolean
  host?: HostFirewallPublishedPort
  managed: boolean
  open: boolean
  onToggle: () => void
}) {
  const { t } = useTranslation('exposure')
  const [restricting, setRestricting] = useState(false)
  const remove = useRemoveRestriction()
  const [confirming, setConfirming] = useState(false)
  const port = `${finding.host_port}/${finding.protocol}`

  function onRemove() {
    setConfirming(false)
    remove.mutate(
      { port: finding.host_port, protocol: finding.protocol },
      {
        onSuccess: () =>
          toast.add({ title: t('removedToast'), type: 'success' }),
        onError: (err) =>
          toast.add({
            title: t('failedToast'),
            description: err.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <Fragment>
      <DataListRow
        wrapStatus
        leading={
          <GlassTile tone={CLASS_TONE[finding.class]} size="sm">
            <GlobeGlassIcon />
          </GlassTile>
        }
        title={
          <span className="font-mono">
            {port} <span className="font-sans">{finding.container}</span>
          </span>
        }
        subtitle={`${t(`owner.${finding.owner.kind}`, { name: finding.owner.name })} · ${finding.binds.join(', ')}`}
        status={
          <span className="flex flex-wrap items-center gap-1">
            {host && portState(host, managed).variant !== 'muted' ? (
              <HostBadge port={host} managed={managed} />
            ) : null}
            <Badge variant={SEVERITY_VARIANT[finding.severity]}>
              {t(`severity.${finding.severity}`)}
            </Badge>
            <Badge variant={CLASS_VARIANT[finding.class]}>
              {t(`class.${finding.class}`)}
            </Badge>
          </span>
        }
        menu={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-expanded={open}
            aria-label={open ? t('hideDetails') : t('details')}
            onClick={onToggle}
          >
            {open ? (
              <ChevronDownGlassIcon size="1.4em" aria-hidden="true" />
            ) : (
              <ChevronRightGlassIcon size="1.4em" aria-hidden="true" />
            )}
          </Button>
        }
      />
      {open ? (
        <li className="space-y-2 rounded-md bg-muted/30 p-3 text-sm">
          <p>{finding.explanation}</p>
          {finding.recommendation ? (
            <p className="text-muted-foreground">{finding.recommendation}</p>
          ) : null}
          {finding.restriction ? (
            <p className="text-xs">
              {t('restrictedTo', {
                sources: finding.restriction.allow.join(', '),
              })}
            </p>
          ) : null}
          {finding.outside_check.status !== 'not_run' ? (
            <p className="text-xs text-muted-foreground">
              {t(`outside.${finding.outside_check.status}`)}
              {finding.outside_check.detail
                ? `: ${finding.outside_check.detail}`
                : ''}
            </p>
          ) : null}
          {finding.cannot_restrict_reason ? (
            <p className="text-xs text-muted-foreground">
              {finding.cannot_restrict_reason}
            </p>
          ) : null}
          <div className="flex gap-2">
            {local && finding.can_restrict ? (
              <Button size="sm" onClick={() => setRestricting(true)}>
                {t('restrict')}
              </Button>
            ) : null}
            {local && finding.restriction ? (
              <Button
                size="sm"
                variant="outline"
                disabled={remove.isPending}
                onClick={() => setConfirming(true)}
              >
                {t('remove')}
              </Button>
            ) : null}
          </div>
          <ConfirmDialog
            open={confirming}
            onOpenChange={setConfirming}
            tone="destructive"
            title={t('removeConfirm.title', { port })}
            description={t('removeConfirm.body', {
              port,
              sources: finding.restriction?.allow.join(', ') ?? '',
              binds: finding.binds.join(', '),
            })}
            confirmLabel={t('remove')}
            onConfirm={onRemove}
          />
          {restricting ? (
            <ExposureRestrictDialog
              finding={finding}
              open={restricting}
              onOpenChange={setRestricting}
            />
          ) : null}
        </li>
      ) : null}
    </Fragment>
  )
}

/** ExposureCard lists every published container port and how reachable it is; it is read-only until the operator opens the restrict dialog. */
export function ExposureCard() {
  const { t } = useTranslation('exposure')
  const [probe, setProbe] = useState(false)
  const [openKey, setOpenKey] = useState<string | null>(null)
  const { data, isFetching, isError, refetch } = useExposure(probe)
  const host = useHostFirewall()
  const managed = host.data ? hostFacts(host.data).managed : false

  const rows = publishedRows(data, host.data)
  const nodes = data?.nodes ?? []
  const unreadable = nodes.filter((n) => !n.rules_readable && n.local)

  return (
    <SectionCard
      title={t('title')}
      help={<InfoTip label={t('title')}>{t('description')}</InfoTip>}
      actions={
        <Button
          variant="outline"
          size="sm"
          disabled={isFetching}
          onClick={() => setProbe(true)}
        >
          {isFetching && probe ? t('probing') : t('probe')}
        </Button>
      }
    >
      <div className="space-y-3 text-sm">
        {probe ? (
          <p className="text-xs text-muted-foreground">{t('probeNote')}</p>
        ) : null}
        {nodes
          .filter((n) => n.status !== 'ok')
          .map((n) => (
            <p key={n.node_id || 'local'} className="text-xs text-destructive">
              {n.node_name}: {t('nodeUnreachable', { error: n.error })}
            </p>
          ))}
        {unreadable.map((n) => (
          <p
            key={n.node_id || 'local'}
            className="text-xs text-muted-foreground"
          >
            {t('rulesUnreadable', { reason: n.rules_note })}
          </p>
        ))}
        {isError ? (
          <CardError retrying={isFetching} onRetry={() => void refetch()} />
        ) : null}
        {!data && !isError ? <CardLoading /> : null}
        {data && rows.length === 0 ? (
          <div className="flex items-center gap-3">
            <GlassTile tone="success">
              <ShieldCheckGlassIcon />
            </GlassTile>
            <div className="min-w-0 flex-1">
              <p className="font-medium">{t('emptyTitle')}</p>
              <p className="text-xs text-muted-foreground">{t('emptyBody')}</p>
            </div>
          </div>
        ) : null}
        {rows.length > 0 ? (
          <ul aria-label={t('tableLabel')}>
            {rows.map(({ key, finding, local, host: port }) =>
              finding ? (
                <FindingRow
                  key={key}
                  finding={finding}
                  local={local}
                  host={port}
                  managed={managed}
                  open={openKey === key}
                  onToggle={() => setOpenKey(openKey === key ? null : key)}
                />
              ) : port ? (
                <HostPortRow key={key} port={port} managed={managed} />
              ) : null,
            )}
          </ul>
        ) : null}
      </div>
    </SectionCard>
  )
}
