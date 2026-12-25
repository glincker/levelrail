import { useTranslation } from 'react-i18next'
import {
  CpuGlassIcon,
  DatabaseGlassIcon,
  MemoryStickGlassIcon,
  ServerGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { formatSize } from '../../lib/format'
import { useDockerHealth } from '../../queries/dockerIntegration'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { useUsageSummary } from '../../queries/usageSummary'
import { BrandIcon } from '../BrandIcon'
import { rise } from './rise'

interface Fact {
  id: 'system' | 'engine' | 'cpu' | 'memory' | 'disk'
  icon: UiIcon | null
  value: string
  detail?: string
}

/** ServerFacts is the server in one line; a reading the API does not have is left out. */
export function ServerFacts() {
  const { t } = useTranslation('onboarding')
  const docker = useDockerHealth().data
  const node = useFleetResourceUsage().data?.nodes.find((n) => n.is_local)
  const cores = useUsageSummary().data?.local_cpu_cores
  const free = (bytes: number) => t('server.free', { size: formatSize(bytes) })
  const busy = node?.host_cpu_busy_percent

  const facts: Fact[] = []
  if (docker?.os)
    facts.push({
      id: 'system',
      icon: ServerGlassIcon,
      value: docker.os,
      detail: docker.arch,
    })
  if (docker?.version)
    facts.push({
      id: 'engine',
      icon: null,
      value: docker.version,
      detail: docker.runtime_kind,
    })
  if (cores)
    facts.push({
      id: 'cpu',
      icon: CpuGlassIcon,
      value: t('server.cores', { n: cores }),
      detail:
        busy === undefined
          ? undefined
          : t('server.busy', { percent: Math.round(busy) }),
    })
  if (node?.memory_total_bytes)
    facts.push({
      id: 'memory',
      icon: MemoryStickGlassIcon,
      value: formatSize(node.memory_total_bytes),
      detail:
        node.memory_available_bytes === undefined
          ? undefined
          : free(node.memory_available_bytes),
    })
  if (node?.disk_total_bytes)
    facts.push({
      id: 'disk',
      icon: DatabaseGlassIcon,
      value: formatSize(node.disk_total_bytes),
      detail:
        node.disk_used_bytes === undefined
          ? undefined
          : free(node.disk_total_bytes - node.disk_used_bytes),
    })
  if (facts.length === 0) return null

  return (
    <dl
      aria-label={t('server.factsLabel')}
      className="grid grid-cols-[repeat(auto-fit,minmax(6rem,1fr))] gap-3"
    >
      {facts.map(({ id, icon: Icon, value, detail }, i) => (
        <div
          key={id}
          className={cn('min-w-0 rounded-xl bg-foreground/4 p-3', rise(i))}
        >
          <dt className="flex items-center gap-1.5 text-sm text-muted-foreground">
            {Icon ? (
              <Icon aria-hidden="true" className="size-4.5 text-brand" />
            ) : (
              <BrandIcon name="docker" className="size-4.5" />
            )}
            {t(`server.fact.${id}`)}
          </dt>
          <dd className="mt-1 min-w-0">
            <TruncatedText
              as="span"
              text={value}
              className="block truncate text-base font-semibold tabular-nums"
            />
            {detail ? (
              <TruncatedText
                as="span"
                text={detail}
                className="block truncate text-sm text-muted-foreground tabular-nums"
              />
            ) : null}
          </dd>
        </div>
      ))}
    </dl>
  )
}

// ref: 15293400e85a
