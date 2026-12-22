import { useState, type MouseEvent, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  DatabaseGlassIcon,
  LayersGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { brandSurfaceClass } from '@/lib/engineBrand'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import {
  buildStations,
  foldStations,
  type Station,
  type StationState,
} from '../../lib/dashboardRail'
import {
  buildHostGauges,
  ratio,
  type HostGauge,
} from '../../lib/fleetResources'
import {
  appSampleQueryOptions,
  appsSummaryQueryOptions,
} from '../../queries/appPages'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useDatabases } from '../../queries/databases'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { logoIdForImage } from '../../lib/imageLogo'
import { BrandIcon } from '../BrandIcon'
import { TemplateLogo } from '../TemplateLogo'
import '../../styles/railMotion.css'

type Look = 'bad' | 'warn' | 'busy' | 'ok' | 'idle'

const LOOK: Record<StationState, Look> = {
  failing: 'bad',
  noBackup: 'warn',
  checkBackup: 'warn',
  deploying: 'busy',
  running: 'ok',
  asleep: 'idle',
  stopped: 'idle',
}

const TEXT: Record<Look, string> = {
  bad: 'text-tone-danger',
  warn: 'text-tone-warning',
  busy: 'text-tone-info',
  ok: 'text-tone-success',
  idle: 'text-muted-foreground',
}

const RING: Record<Look, string> = {
  bad: 'ring-tone-danger-solid',
  warn: 'ring-tone-warning-solid',
  busy: 'ring-tone-info-border',
  ok: 'ring-tone-success-border',
  idle: 'ring-border',
}

const FULL = 100

/** One stop on the track. Only trouble and the server keep a caption; the rest say their name when pointed at. */
function Stop({
  look,
  icon,
  name,
  state,
  caption = look === 'bad' || look === 'warn' || look === 'busy',
  link,
  nameLink,
  end = false,
}: {
  look: Look
  icon: ReactNode
  name: string
  state?: string
  caption?: boolean
  link: ReactNode
  /** Where the caption's name goes; a clipped name is then a link that also reveals itself. */
  nameLink?: Record<string, unknown>
  end?: boolean
}) {
  const [tapped, setTapped] = useState(false)
  const bad = look === 'bad'
  const title = (
    <span title={name} className="truncate font-medium text-foreground">
      {name}
    </span>
  )
  // Touch has no hover, so the first tap names a quiet stop and the next one opens it.
  const onClickCapture = (e: MouseEvent) => {
    if (caption || tapped || !window.matchMedia('(hover: none)').matches) return
    e.preventDefault()
    e.stopPropagation()
    setTapped(true)
  }
  return (
    <li
      onClickCapture={onClickCapture}
      onBlur={() => {
        setTapped(false)
      }}
      className={cn(
        'group relative flex snap-start flex-col items-center text-center first:items-start first:text-left hover:z-30 focus-within:z-30',
        caption ? 'min-w-24' : 'min-w-14',
        end ? 'min-w-40 flex-none last:items-end last:text-right' : 'flex-1',
        TEXT[look],
      )}
    >
      {bad ? (
        <span
          aria-hidden="true"
          className="absolute inset-x-0 top-[0.9375rem] h-0.5 bg-linear-to-r from-transparent via-current to-transparent group-first:from-current"
        />
      ) : null}
      <span aria-hidden="true" className="relative flex h-8 items-center">
        {look === 'idle' ? null : (
          <span
            className={cn(
              'absolute inset-0 rounded-full bg-current blur-md contrast-more:hidden',
              'opacity-15 dark:opacity-25',
            )}
          />
        )}
        <span
          className={cn(
            'relative flex items-center justify-center rounded-lg bg-card text-foreground ring-1 transition-colors group-hover:bg-muted',
            'size-8 [&_svg]:size-4.5',
            RING[look],
            look === 'idle' && 'text-muted-foreground',
          )}
        >
          {icon}
        </span>
        {caption ? null : (
          <span
            className={cn(
              'pointer-events-none absolute flex h-6 max-w-52 items-center gap-1.5 rounded-full bg-popover px-2.5 text-xs whitespace-nowrap shadow-sm ring-1 ring-border',
              end ? 'right-full mr-1.5' : 'left-full ml-1.5',
              'opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 motion-reduce:transition-none',
            )}
          >
            {title}
            {state}
          </span>
        )}
      </span>
      {caption ? (
        <span
          className={cn(
            'mt-1 flex flex-col px-1 text-xs leading-4 group-first:pl-0',
            end ? 'max-w-60 items-end' : 'w-0 min-w-full',
          )}
        >
          <TruncatedText
            text={name}
            as={nameLink ? Link : 'span'}
            tagProps={nameLink}
            className={cn(
              'font-medium text-foreground',
              nameLink && 'relative z-30',
            )}
          />
          {state}
        </span>
      ) : null}
      {link}
    </li>
  )
}

const HIT =
  'absolute inset-0 z-20 rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset'

function StationStop({ station }: { station: Station }) {
  const { t } = useTranslation('dashboard')
  const { brand, kind, name } = station
  const logo = logoIdForImage(station.image ?? '')
  const Fallback = kind === 'app' ? BoxGlassIcon : DatabaseGlassIcon
  const state = t(`rail.state.${station.state}`)
  const label = `${name}, ${t(`rail.${kind}`)}, ${state}`
  return (
    <Stop
      look={LOOK[station.state]}
      name={name}
      nameLink={{
        to: kind === 'app' ? '/apps/$name' : '/databases/$name',
        params: { name },
      }}
      state={state}
      icon={
        brand ? (
          <BrandIcon name={brand} className={brandSurfaceClass(brand)} />
        ) : logo ? (
          <span className="flex dark:rounded-sm dark:bg-white dark:p-0.5">
            <TemplateLogo
              id={logo}
              className="size-4.5 dark:size-4"
              fallback={<Fallback />}
            />
          </span>
        ) : (
          <Fallback />
        )
      }
      link={
        kind === 'app' ? (
          <Link
            to="/apps/$name"
            params={{ name }}
            aria-label={label}
            className={HIT}
          />
        ) : (
          <Link
            to="/databases/$name"
            params={{ name }}
            aria-label={label}
            className={HIT}
          />
        )
      }
    />
  )
}

const tightest = (host: HostGauge) =>
  // The tighter of the two is what limits the next deploy.
  (['memory', 'disk'] as const)
    .flatMap((kind) => {
      const g = host[kind]
      return g ? [{ kind, used: ratio(g.usedBytes, g.totalBytes) }] : []
    })
    .sort((a, b) => b.used - a.used)[0]

/** The fullest server, standing off the track since not everything on it runs there. */
function ServerStop({ hosts }: { hosts: HostGauge[] }) {
  const { t } = useTranslation('dashboard')
  const [host] = [...hosts].sort(
    (a, b) => (tightest(b)?.used ?? 0) - (tightest(a)?.used ?? 0),
  )
  if (!host) return null
  const more = hosts.length - 1
  const top = tightest(host)
  const capacity = top
    ? t(`rail.${top.kind}`, { percent: Math.round(top.used * FULL) })
    : undefined
  const others = more > 0 ? t('greeting.more', { count: more }) : undefined
  const label = [host.name, t('rail.server'), capacity, others]
    .filter(Boolean)
    .join(', ')
  return (
    <Stop
      end
      caption
      look="idle"
      icon={<ServerGlassIcon />}
      name={more > 0 ? `${host.name} +${String(more)}` : host.name}
      nameLink={
        more > 0
          ? { to: '/nodes' }
          : { to: '/nodes/$id', params: { id: host.id } }
      }
      state={capacity}
      link={
        more > 0 ? (
          <Link to="/nodes" aria-label={label} className={HIT} />
        ) : (
          <Link
            to="/nodes/$id"
            params={{ id: host.id }}
            aria-label={label}
            className={HIT}
          />
        )
      }
    />
  )
}

/** The track: trouble and deploys as stops on one line. A healthy fleet has none, the headline says it all. */
export function DashboardRail() {
  const { t } = useTranslation('dashboard')
  const summary = useQuery(appsSummaryQueryOptions()).data
  const sample = useQuery(appSampleQueryOptions()).data
  const databases = useDatabases().data
  const readiness = useBackupReadiness().data
  const usage = useFleetResourceUsage().data

  if (!summary || !sample) return null
  const { shown, moreFailing, moreHealthy, failingTo, healthyTo } =
    foldStations(buildStations(sample, databases ?? [], readiness), {
      apps: summary.total,
      runningApps: summary.running,
      failingApps: summary.failing,
    })
  if (shown.length === 0) return null
  const hosts = buildHostGauges(usage?.nodes ?? [], undefined)
  const busy =
    summary.deploying > 0 || shown.some((s) => s.state === 'deploying')
  return (
    <div className="-mx-4 -my-3 overflow-x-auto overscroll-x-contain px-4 py-3 [scrollbar-width:none] max-sm:hidden [&::-webkit-scrollbar]:hidden">
      <ul
        aria-label={t('rail.label')}
        className="flex w-full min-w-max gap-4 motion-safe:animate-[rail-draw_900ms_cubic-bezier(0.2,0.8,0.2,1)]"
      >
        <li className="relative flex-1">
          {/* Two rails on faint sleepers, level with the icons. */}
          <span
            aria-hidden="true"
            className="absolute inset-x-0 top-2.5 h-3 overflow-hidden"
          >
            <span className="absolute inset-0 bg-[repeating-linear-gradient(90deg,var(--border)_0_2px,transparent_2px_12px)] opacity-70" />
            <span className="absolute inset-x-0 top-[3px] h-px bg-foreground/25" />
            <span className="absolute inset-x-0 bottom-[3px] h-px bg-foreground/25" />
            {busy ? (
              <span className="absolute inset-0 hidden motion-safe:block motion-safe:animate-[rail-run_2.8s_cubic-bezier(0.45,0,0.55,1)_infinite]">
                <span className="absolute inset-y-[3px] left-0 w-[12%] bg-linear-to-r from-transparent to-tone-info" />
              </span>
            ) : null}
          </span>
          <ul className="relative flex w-full">
            {shown.map((s) => (
              <StationStop key={s.key} station={s} />
            ))}
            {moreFailing > 0 ? (
              <Stop
                look="bad"
                icon={
                  <span className="text-sm font-semibold tabular-nums">
                    +{moreFailing}
                  </span>
                }
                name={t('greeting.more', { count: moreFailing })}
                state={t('rail.state.failing')}
                link={
                  <Link
                    to={failingTo}
                    search={
                      failingTo === '/apps' ? { status: 'failing' } : undefined
                    }
                    aria-label={`${t('greeting.more', { count: moreFailing })}, ${t('rail.state.failing')}`}
                    className={HIT}
                  />
                }
              />
            ) : null}
            {moreHealthy > 0 ? (
              <Stop
                caption
                look="ok"
                icon={<LayersGlassIcon />}
                name={t('rail.healthy', { number: moreHealthy })}
                link={
                  <Link
                    to={healthyTo}
                    aria-label={t('rail.healthy', { number: moreHealthy })}
                    className={HIT}
                  />
                }
              />
            ) : null}
          </ul>
        </li>
        <ServerStop hosts={hosts} />
      </ul>
    </div>
  )
}

// ref: 4f40b6456504
