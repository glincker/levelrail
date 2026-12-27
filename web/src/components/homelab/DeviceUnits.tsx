import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  NetworkGlassIcon,
  RouterGlassIcon,
  SensorNodeGlassIcon,
  WifiHighGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import type { NodeResource } from '../../types/nodeDetail'
import { RelativeTime } from '../kit/RelativeTime'
import { StatusShape } from '../kit/StatusShape'
import { NasChassis, VolumeGauges } from '../nas/NasChassis'
import { LEVEL_STATE, type NasLevel } from '../nas/nasModel'
import {
  deviceLevel,
  deviceProblems,
  nasProblems,
  nasUnitLevel,
  nodeLevel,
  nodeProblems,
  type NasUnit,
} from './homelabModel'
import { fixClass, ProblemLines } from './ProblemLines'
import type { DeviceKind, NetworkDevice } from '../../queries/networkDevices'

const NAME_LINK =
  'rounded-sm text-sm font-semibold wrap-anywhere outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring'
const PLATE = 'rounded-lg bg-(--glinr-surface-sunken) ring-1 ring-border'
const SEGMENTS = 12
// A troubled device takes the whole row with its fix beside it, so neighbours stay level.
const BESIDE = 'md:border-t-0 md:[&>li:first-child]:pt-0'

/** Shown only while nothing is wrong; otherwise the problem line states the status. */
function Status({
  level,
  label,
}: Readonly<{ level: NasLevel; label: string }>) {
  return (
    <span className="flex shrink-0 items-center gap-1.5 text-xs leading-5">
      <StatusShape state={LEVEL_STATE[level]} />
      {label}
    </span>
  )
}

function percent(used?: number, total?: number): number | undefined {
  return used === undefined || !total
    ? undefined
    : Math.round((used / total) * 100)
}

/** A front panel level meter; the number beside it carries the value. */
function Meter({ name, value }: Readonly<{ name: string; value?: number }>) {
  const { t } = useTranslation('homelab')
  const lit = value === undefined ? 0 : Math.ceil((value / 100) * SEGMENTS)
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <dt className="text-xs text-muted-foreground">{name}</dt>
      <dd className="flex flex-col gap-1">
        {value === undefined ? (
          <>
            <span aria-hidden="true" className="h-2" />
            <span className="text-xs text-muted-foreground">{t('noData')}</span>
          </>
        ) : (
          <>
            <span aria-hidden="true" className="flex h-2 gap-px">
              {Array.from({ length: SEGMENTS }, (_, i) => (
                <span
                  key={i}
                  className={cn(
                    'flex-1 first:rounded-l-sm last:rounded-r-sm',
                    i < lit ? 'bg-tone-info-solid' : 'bg-foreground/10',
                  )}
                />
              ))}
            </span>
            <span className="text-xs tabular-nums">
              {`${String(Math.round(value))}%`}
            </span>
          </>
        )}
      </dd>
    </div>
  )
}

export function ServerUnit({
  node,
  usage,
}: Readonly<{ node: NodeResource; usage?: NodeResourceUsage }>) {
  const { t } = useTranslation('homelab')
  const level = nodeLevel(node)
  const offline = node.status === 'offline'
  const free = usage?.memory_available_bytes
  const memory =
    free === undefined
      ? undefined
      : percent(
          (usage?.memory_total_bytes ?? 0) - free,
          usage?.memory_total_bytes,
        )
  const problems = nodeProblems(node)
  return (
    <li className="flex min-w-0 flex-col">
      <div className={cn(PLATE, 'flex flex-1 flex-col gap-2 p-3')}>
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <h3 className="leading-5">
              <Link
                to="/nodes/$id"
                params={{ id: node.id }}
                className={NAME_LINK}
              >
                {node.name}
              </Link>
            </h3>
            <p className="font-mono text-xs break-all text-muted-foreground">
              {node.address ?? ' '}
            </p>
          </div>
          {problems.length === 0 ? (
            <Status level={level} label={t(`server.${node.status}`)} />
          ) : null}
        </div>
        {offline ? (
          // An offline server's last numbers are stale, so they are not shown.
          <p className="text-xs text-muted-foreground">
            {node.last_seen_at ? (
              <>
                {t('lastSeen')} <RelativeTime at={node.last_seen_at} />
              </>
            ) : (
              t('noData')
            )}
          </p>
        ) : (
          <dl className="grid grid-cols-3 gap-3">
            <Meter name={t('meter.cpu')} value={usage?.host_cpu_busy_percent} />
            <Meter name={t('meter.memory')} value={memory} />
            <Meter
              name={t('meter.disk')}
              value={percent(usage?.disk_used_bytes, usage?.disk_total_bytes)}
            />
          </dl>
        )}
        <ProblemLines problems={problems} className="mt-auto" />
      </div>
    </li>
  )
}

export function NasBox({
  unit,
  loading,
}: Readonly<{ unit: NasUnit; loading: boolean }>) {
  const { t } = useTranslation('homelab')
  const level = nasUnitLevel(unit)
  const health = unit.failed ? undefined : unit.health
  const system = health?.system
  const problems = nasProblems(unit)
  const troubled = problems.length > 0
  let state: string | null = null
  if (loading) state = t('checking')
  else if (!troubled) state = t(`level.${level}`)
  return (
    <li
      className={cn(
        'grid min-w-0 grow content-start gap-x-8 gap-y-2',
        troubled ? 'basis-full md:grid-cols-2' : 'basis-full md:basis-80',
      )}
    >
      <div className="flex items-start gap-3">
        <NasChassis health={health} />
        <div className="flex min-w-0 flex-1 flex-col gap-2">
          <div>
            <h3 className="leading-5">
              <Link
                to="/storage/nas"
                search={{ host: unit.host }}
                className={NAME_LINK}
              >
                {unit.host}
              </Link>
            </h3>
            <p className="text-xs text-muted-foreground tabular-nums">
              {[
                state,
                system?.model,
                system?.temperature_c
                  ? `${String(system.temperature_c)} °C`
                  : null,
              ]
                .filter(Boolean)
                .join(' · ')}
            </p>
          </div>
          {health?.reachable ? <VolumeGauges health={health} /> : null}
        </div>
      </div>
      <ProblemLines problems={problems} className={BESIDE} />
    </li>
  )
}

const GEAR_ICON: Record<DeviceKind, typeof RouterGlassIcon> = {
  router: RouterGlassIcon,
  switch: NetworkGlassIcon,
  access_point: WifiHighGlassIcon,
  iot: SensorNodeGlassIcon,
  other: NetworkGlassIcon,
}

export function GearUnit({
  device,
  onEdit,
}: Readonly<{ device: NetworkDevice; onEdit: () => void }>) {
  const { t } = useTranslation('homelab')
  const problems = deviceProblems(device)
  const troubled = problems.length > 0
  const Icon = GEAR_ICON[device.kind]
  return (
    <li
      className={cn(
        PLATE,
        'grid min-w-0 grow content-center gap-x-8 gap-y-2 px-3 py-2',
        troubled ? 'basis-full md:grid-cols-2' : 'basis-56',
      )}
    >
      <div className="flex items-center gap-2">
        <Icon aria-hidden="true" className="size-5 shrink-0" />
        <div className="min-w-0 flex-1">
          <h3 className="leading-5">
            <button
              type="button"
              onClick={onEdit}
              className={cn(NAME_LINK, 'text-left')}
            >
              {device.name}
            </button>
          </h3>
          <p className="font-mono text-xs break-all text-muted-foreground">
            {device.address}
          </p>
          {device.cert_expires_at && !device.cert_status ? (
            <p className="text-xs text-muted-foreground tabular-nums">
              {t('certEnds', { date: device.cert_expires_at.slice(0, 10) })}
            </p>
          ) : null}
        </div>
        {troubled ? null : (
          <Status level={deviceLevel(device)} label={t(device.status)} />
        )}
      </div>
      <ProblemLines
        problems={problems}
        className={BESIDE}
        action={
          device.admin_url
            ? undefined
            : (p) => (
                <button
                  type="button"
                  onClick={onEdit}
                  className={fixClass(p.severity)}
                >
                  {t('device.edit')}
                </button>
              )
        }
      />
    </li>
  )
}

// ref: 977a5bfb0fc8
