import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { PageBanner } from '../PageBanner'
import { AttentionList } from './AttentionList'
import { BackupsCard } from './BackupsCard'
import { HealthSummary, type Group } from './HealthSummary'
import { findProblems, nasUnitLevel, nodeLevel } from './homelabModel'
import { NasCard } from './NasCard'
import { NetworkCard } from './NetworkCard'
import { ServerCard } from './ServerCard'
import { useHomelab } from './useHomelab'

const ADD = [
  { id: 'server', to: '/nodes' },
  { id: 'nas', to: '/storage/nas' },
  { id: 'share', to: '/settings/network-shares' },
] as const

export function HomelabPage() {
  const { t } = useTranslation('homelab')
  const lab = useHomelab()
  const nodes = lab.nodes.data ?? []
  const problems = findProblems({
    nas: lab.nas,
    nodes,
    devices: lab.devices,
    backups: lab.backups.data,
  })
  const groups: Group[] = [
    { id: 'nas', levels: lab.nas.map(nasUnitLevel) },
    { id: 'servers', levels: nodes.map(nodeLevel) },
    {
      id: 'network',
      levels: lab.devices.map((d) => (d.online ? 'ok' : 'warning')),
    },
  ]
  const critical = problems.filter((p) => p.severity === 'critical').length

  return (
    <div className="mx-auto flex w-full max-w-(--glinr-content-max) min-w-0 flex-col gap-(--glinr-page-gap)">
      <PageBanner
        size="compact"
        titleKey="homelab:title"
        descriptionKey="homelab:description"
        action={
          <div className="flex flex-wrap gap-2">
            {ADD.map((a) => (
              <Link
                key={a.id}
                to={a.to}
                className={cn(
                  buttonVariants({ size: 'sm', variant: 'outline' }),
                )}
              >
                <PlusGlassIcon className="size-3.5" aria-hidden="true" />
                {t(`add.${a.id}`)}
              </Link>
            ))}
          </div>
        }
      />

      <HealthSummary
        groups={groups}
        critical={critical}
        warning={problems.length - critical}
        loading={lab.loading}
        failed={lab.failed}
      />

      {lab.loading && problems.length === 0 ? null : (
        <AttentionList problems={problems} />
      )}

      <section
        id="homelab-nas"
        aria-label={t('group.nas')}
        className="flex scroll-mt-20 flex-col gap-2"
      >
        <h2 className="text-sm font-semibold">{t('group.nas')}</h2>
        {lab.nas.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t(
              lab.monitored.isError
                ? 'notLoaded'
                : lab.loading
                  ? 'checking'
                  : 'noNas',
            )}
          </p>
        ) : (
          <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
            {lab.nas.map((unit) => (
              <NasCard key={unit.host} unit={unit} />
            ))}
          </div>
        )}
      </section>

      <section
        id="homelab-servers"
        aria-label={t('group.servers')}
        className="flex scroll-mt-20 flex-col gap-2"
      >
        <h2 className="text-sm font-semibold">{t('group.servers')}</h2>
        {nodes.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t(
              lab.nodes.isError
                ? 'notLoaded'
                : lab.nodes.isPending
                  ? 'checking'
                  : 'noServers',
            )}
          </p>
        ) : (
          <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
            {nodes.map((node) => (
              <ServerCard
                key={node.id}
                node={node}
                usage={lab.usage?.nodes.find((u) => u.node_id === node.id)}
              />
            ))}
          </div>
        )}
      </section>

      <div
        id="homelab-network"
        className="grid scroll-mt-20 gap-4 lg:grid-cols-2"
      >
        <NetworkCard devices={lab.devices} />
        <BackupsCard
          summary={lab.backups.data}
          failed={lab.backups.isError}
          targets={lab.targets.data?.length}
        />
      </div>
    </div>
  )
}

// ref: 2c316674c02b
