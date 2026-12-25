import { Summary } from '@/components/ui/summary'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useAdoptDiscovery,
  useRecordInPlace,
  type AdoptCandidate,
  type AdoptContainer,
  type AdoptNote,
} from '../../queries/adoptDiscovery'
import { AdoptFolders } from './AdoptFolders'

function ContainerRow({ container }: { container: AdoptContainer }) {
  const { t } = useTranslation('migrate')
  const ports = container.ports.map((p) =>
    p.host_port
      ? `${p.host_port}:${p.container_port}/${p.protocol}`
      : `${p.container_port}/${p.protocol}`,
  )
  const mounts = container.mounts.map(
    (m) => `${m.name || m.source || m.type}:${m.target}`,
  )
  const rows = [
    { label: t('adopt.ports'), value: ports.join(', ') },
    { label: t('adopt.mounts'), value: mounts.join(', ') },
    { label: t('adopt.networks'), value: container.networks.join(', ') },
    { label: t('adopt.restart'), value: container.restart_policy },
  ]
  return (
    <li className="space-y-1 rounded-md border p-3 text-sm">
      <p className="font-medium break-all">
        {container.name}{' '}
        <span className="text-muted-foreground font-normal">
          {container.image} ({container.state})
        </span>
      </p>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        {rows.map((r) => (
          <div key={r.label} className="contents">
            <dt className="text-muted-foreground">{r.label}</dt>
            <dd className="break-all">{r.value || t('adopt.none')}</dd>
          </div>
        ))}
      </dl>
      {container.env.length > 0 && (
        <details>
          <Summary>{t('adopt.envNames', { n: container.env.length })}</Summary>
          <ul className="mt-1 flex flex-wrap gap-1">
            {container.env.map((e) => (
              <li key={e.name}>
                <Badge variant={e.secret ? 'warning' : 'info'}>
                  {e.secret ? t('adopt.secretName', { name: e.name }) : e.name}
                </Badge>
              </li>
            ))}
          </ul>
        </details>
      )}
    </li>
  )
}

function Notes({
  title,
  notes,
  containers,
}: {
  title: string
  notes: AdoptNote[]
  containers: AdoptContainer[]
}) {
  const { t } = useTranslation('migrate')
  if (notes.length === 0) return null
  return (
    <div className="text-sm">
      <h4 className="font-medium">{title}</h4>
      <ul className="list-disc ps-5">
        {notes.map((n, i) => {
          const owner = containers.find((c) =>
            n.message.startsWith(`${c.name}: `),
          )
          return (
            <li key={`${n.code}-${i}`} className="break-all">
              {owner ? `${owner.name}: ` : ''}
              {t(`adopt.notes.${n.code}`, {
                subject: n.subject ?? '',
                defaultValue: n.message,
              })}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

function CandidateCard({ candidate }: { candidate: AdoptCandidate }) {
  const { t } = useTranslation('migrate')
  const { t: tx } = useTranslation('externalApps')
  const record = useRecordInPlace()
  const creates = candidate.would_create.map(
    (r) => `${t(`adopt.resource.${r.type}`)} ${r.name}`,
  )
  return (
    <section className="bg-card space-y-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold break-all">{candidate.name}</h3>
        <Badge variant={candidate.kind === 'unknown' ? 'warning' : 'info'}>
          {t(`adopt.kind.${candidate.kind}`)}
        </Badge>
        {candidate.adopted ? (
          <Badge variant="info">{t('inPlace.recorded')}</Badge>
        ) : (
          candidate.kind !== 'unknown' && (
            <Button
              size="sm"
              className="ms-auto"
              disabled={record.isPending}
              onClick={() => {
                record.mutate(candidate.id)
              }}
            >
              {t('inPlace.keep')}
            </Button>
          )
        )}
      </div>
      {candidate.kind !== 'unknown' && !candidate.adopted && (
        <p className="text-muted-foreground text-sm">{tx('explain')}</p>
      )}
      {record.isError && (
        <Banner variant="critical" title={record.error.message} />
      )}
      <ul className="grid gap-2 lg:grid-cols-2">
        {candidate.containers.map((c) => (
          <ContainerRow key={c.id} container={c} />
        ))}
      </ul>
      <p className="text-sm">
        <span className="font-medium">{t('adopt.wouldCreate')}</span>{' '}
        {creates.join(', ') || t('adopt.nothing')}
      </p>
      <Notes
        title={t('adopt.unknowns')}
        notes={candidate.unknowns}
        containers={candidate.containers}
      />
      <Notes
        title={t('adopt.cannotCarry')}
        notes={candidate.cannot_carry}
        containers={candidate.containers}
      />
      <Notes
        title={t('adopt.risks')}
        notes={candidate.risks}
        containers={candidate.containers}
      />
    </section>
  )
}

export function AdoptPanel() {
  return (
    <div className="space-y-8">
      <AdoptFolders />
      <HostContainers />
    </div>
  )
}

/** HostContainers lists what already runs on this server and can be kept as it is. */
export function HostContainers() {
  const { t } = useTranslation('migrate')
  const q = useAdoptDiscovery()
  if (q.isPending) return <Skeleton className="h-40 w-full rounded-lg" />
  if (q.isError) {
    return (
      <Banner variant="critical" title={t('adopt.loadError')}>
        {q.error.message}
      </Banner>
    )
  }
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground text-sm">
          {t('adopt.intro', { n: q.data.managed_excluded })}
        </p>
        <Button
          variant="outline"
          size="sm"
          disabled={q.isFetching}
          onClick={() => void q.refetch()}
        >
          <RotateCwGlassIcon className="size-4" />
          {t('adopt.rescan')}
        </Button>
      </div>
      {q.data.candidates.length === 0 ? (
        <EmptyState
          icon={<ServerGlassIcon className="size-6" />}
          title={t('adopt.empty')}
          description={t('adopt.emptyHint')}
        />
      ) : (
        q.data.candidates.map((c) => <CandidateCard key={c.id} candidate={c} />)
      )}
    </div>
  )
}

// ref: f317293d8647
