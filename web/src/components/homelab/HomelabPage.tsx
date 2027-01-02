import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  DatabaseGlassIcon,
  NetworkGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { PageBanner } from '../PageBanner'
import { OutageReport } from './OutageReport'
import { NoticeChannelsCard } from '@/components/NoticeChannelsCard'
import { SnmpPanel } from './SnmpPanel'
import { ProxmoxCard } from './ProxmoxCard'
import { StatusShape } from '../kit/StatusShape'
import { LEVEL_STATE, type NasLevel } from '../nas/nasModel'
import { BackupMap } from './BackupMap'
import { DeviceConfigBackups } from './DeviceConfigBackups'
import { buildLanes, laneSeverities } from './backupLanes'
import { GearUnit, NasBox, ServerUnit } from './DeviceUnits'
import {
  byTrouble,
  deviceLevel,
  deviceProblems,
  nasProblems,
  nasUnitLevel,
  nodeLevel,
  nodeProblems,
} from './homelabModel'
import { NetworkDeviceDialog } from './NetworkDeviceDialog'
import { ScanDevicesDialog } from './ScanDevicesDialog'
import { LanAddressNotice } from '../platform/LanAddressNotice'
import { SQUARE } from './ProblemLines'
import { useHomelab } from './useHomelab'

const ADD = [
  { id: 'server', to: '/nodes' },
  { id: 'nas', to: '/storage/nas' },
  { id: 'share', to: '/settings/network-shares' },
  { id: 'target', to: '/settings/backup-targets' },
] as const

// Trouble sorts first, so what a full shelf leaves out is healthy.
const SHELF_MAX = 12

function Shelf({
  icon,
  label,
  count,
  note,
  layout = 'grid gap-3 sm:grid-cols-2 xl:grid-cols-3',
  empty,
  children,
}: Readonly<{
  icon: ReactNode
  label: string
  count: number
  note?: ReactNode
  layout?: string
  empty?: string
  children: ReactNode
}>) {
  return (
    <section
      aria-label={label}
      className="grid gap-x-5 gap-y-2 p-(--glinr-card-pad) lg:grid-cols-[7rem_minmax(0,1fr)]"
    >
      <header className="flex items-center gap-2 lg:flex-col lg:items-start lg:gap-1">
        <h2 className="flex items-center gap-2 text-sm font-semibold [&_svg]:size-5 [&_svg]:text-muted-foreground">
          {icon}
          {label}
          <span className="font-normal text-muted-foreground tabular-nums">
            {count}
          </span>
        </h2>
        {note}
      </header>
      {empty ? (
        <p className="text-sm text-muted-foreground">{empty}</p>
      ) : (
        <ul className={layout}>{children}</ul>
      )}
    </section>
  )
}

export function HomelabPage() {
  const { t } = useTranslation(['homelab', 'outages'])
  const lab = useHomelab()
  // null is closed, an empty id is a new device.
  const [editing, setEditing] = useState<string | null>(null)
  const devices = lab.devices.data?.devices ?? []
  const nodes = byTrouble(lab.nodes.data ?? [], nodeLevel)
  const nas = byTrouble(lab.nas, nasUnitLevel)
  const coverage = lab.coverage.data
  const lanes = coverage
    ? buildLanes({
        coverage,
        targets: lab.targets.data ?? [],
        shares: lab.shares.data ?? [],
        levelOf: (host) => {
          const unit = lab.nas.find((n) => n.host === host)
          return unit && nasUnitLevel(unit)
        },
      })
    : []

  const severities = [
    ...nas.flatMap(nasProblems).map((p) => p.severity),
    ...nodes.flatMap(nodeProblems).map((p) => p.severity),
    ...devices.flatMap(deviceProblems).map((p) => p.severity),
    ...laneSeverities(lanes),
  ]
  const critical = severities.filter((s) => s === 'critical').length
  const warning = severities.length - critical
  const loading = lab.loading || lab.coverage.isPending
  let verdict: NasLevel = 'ok'
  if (critical > 0) verdict = 'critical'
  else if (warning > 0) verdict = 'warning'
  else if (
    lab.failed ||
    loading ||
    nodes.length + nas.length + devices.length === 0
  )
    verdict = 'unknown'
  const summary = [
    loading ? t('checking') : t(`verdict.${verdict}`),
    critical > 0 ? t('counts.critical', { count: critical }) : null,
    warning > 0 ? t('counts.warning', { count: warning }) : null,
    lab.failed ? t('partial') : null,
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <div className="mx-auto flex w-full max-w-(--glinr-content-max) min-w-0 flex-col gap-(--glinr-page-gap)">
      <PageBanner
        size="compact"
        icon={<StatusShape state={LEVEL_STATE[verdict]} className="size-4" />}
        titleKey="homelab:title"
        descriptionKey="homelab:description"
        descriptionText={summary}
        action={
          <div className="flex flex-wrap gap-2">
            <ScanDevicesDialog />
            <DropdownMenu>
              <DropdownMenuTrigger
                render={<Button variant="outline" className={SQUARE} />}
              >
                <PlusGlassIcon className="size-4" aria-hidden="true" />
                {t('add.open')}
                <ChevronDownGlassIcon className="size-4" aria-hidden="true" />
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                {ADD.map((a) => (
                  <DropdownMenuLinkItem key={a.id} render={<Link to={a.to} />}>
                    {t(`add.${a.id}`)}
                  </DropdownMenuLinkItem>
                ))}
                <DropdownMenuItem onClick={() => setEditing('')}>
                  {t('add.device')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        }
      />

      <LanAddressNotice />

      <div className="glinr-surface divide-y divide-border">
        <Shelf
          icon={<DatabaseGlassIcon aria-hidden="true" />}
          label={t('group.nas')}
          count={nas.length}
          layout="flex flex-wrap gap-4"
          empty={
            nas.length > 0
              ? undefined
              : t(
                  lab.monitored.isError
                    ? 'notLoaded'
                    : lab.monitored.isPending || lab.shares.isPending
                      ? 'checking'
                      : 'noNas',
                )
          }
        >
          {nas.map((unit) => (
            <NasBox
              key={unit.host}
              unit={unit}
              loading={unit.monitored && !unit.health && !unit.failed}
            />
          ))}
        </Shelf>
        <Shelf
          icon={<ServerGlassIcon aria-hidden="true" />}
          label={t('group.servers')}
          count={nodes.length}
          note={
            nodes.length > SHELF_MAX ? (
              <Link
                to="/nodes"
                className="rounded-sm text-xs underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                {t('allServers')}
              </Link>
            ) : null
          }
          empty={
            nodes.length > 0
              ? undefined
              : t(
                  lab.nodes.isError
                    ? 'notLoaded'
                    : lab.nodes.isPending
                      ? 'checking'
                      : 'noServers',
                )
          }
        >
          {nodes.slice(0, SHELF_MAX).map((node) => (
            <ServerUnit
              key={node.id}
              node={node}
              usage={lab.usage?.nodes.find((u) => u.node_id === node.id)}
            />
          ))}
        </Shelf>
        <Shelf
          icon={<NetworkGlassIcon aria-hidden="true" />}
          label={t('group.network')}
          count={devices.length}
          layout="flex flex-wrap gap-3"
          empty={
            devices.length > 0
              ? undefined
              : t(
                  lab.devices.isError
                    ? 'notLoaded'
                    : lab.devices.isPending
                      ? 'checking'
                      : 'noDevices',
                )
          }
        >
          {byTrouble(devices, deviceLevel).map((d) => (
            <GearUnit key={d.id} device={d} onEdit={() => setEditing(d.id)} />
          ))}
        </Shelf>
      </div>

      <SnmpPanel devices={devices} />
      <OutageReport />
      <NoticeChannelsCard
        settingKey="outage.notify_channels"
        title={t('notify.title', { ns: 'outages' })}
        description={t('notify.description', { ns: 'outages' })}
        noChannels={t('notify.noChannels', { ns: 'outages' })}
      />
      <ProxmoxCard />

      <DeviceConfigBackups />

      <BackupMap
        totals
        title={t('map.title')}
        lanes={lanes}
        coverage={coverage}
        failed={lab.coverage.isError}
      />

      {editing === null ? null : (
        <NetworkDeviceDialog
          current={devices.find((d) => d.id === editing)}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  )
}

// ref: 2c316674c02b
