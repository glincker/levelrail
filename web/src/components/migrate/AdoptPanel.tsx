import { useState } from 'react'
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
  type AdoptChoice,
  type AdoptContainer,
  type AdoptNote,
} from '../../queries/adoptDiscovery'
import { AdoptFolders } from './AdoptFolders'
import { MoveBackDialog } from './MoveBackDialog'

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
        <div>
          <p>{t('adopt.envNames', { n: container.env.length })}</p>
          <ul className="mt-1 flex flex-wrap gap-1">
            {container.env.map((e) => (
              <li key={e.name}>
                <Badge variant={e.secret ? 'warning' : 'info'}>
                  {e.secret ? t('adopt.secretName', { name: e.name }) : e.name}
                </Badge>
              </li>
            ))}
          </ul>
        </div>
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

const CHOICES_STORE = 'adopt.choices.v1'
const CHOICES: AdoptChoice[] = ['manage', 'watch', 'ignore']
type Local = Partial<Record<string, AdoptChoice>>

function readChoices(): Local {
  try {
    return JSON.parse(
      window.localStorage.getItem(CHOICES_STORE) ?? '{}',
    ) as Local
  } catch {
    return {}
  }
}

// Watch and ignore are notes in this browser; only manage is sent to the server.
function useLocalChoices() {
  const [choices, setChoices] = useState(readChoices)
  const choose = (id: string, choice: AdoptChoice | undefined) => {
    setChoices((current) => {
      const next = { ...current, [id]: choice }
      window.localStorage.setItem(CHOICES_STORE, JSON.stringify(next))
      return next
    })
  }
  return [choices, choose] as const
}

function CandidateCard({
  candidate,
  choice,
  onChoose,
}: {
  candidate: AdoptCandidate
  choice: AdoptChoice | undefined
  onChoose: (choice: AdoptChoice) => void
}) {
  const { t } = useTranslation('migrate')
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
        {candidate.adopted && (
          <>
            <Badge variant="info">{t('inPlace.recorded')}</Badge>
            <MoveBackDialog app={candidate.name} />
          </>
        )}
      </div>
      {!candidate.adopted && (
        <div className="space-y-2 text-sm">
          {candidate.suggestion && (
            <p>
              <span className="font-medium">
                {t(`adopt.choice.suggested.${candidate.suggestion}`)}
              </span>{' '}
              {t(`adopt.choice.reason.${candidate.suggestion_reason}`, {
                defaultValue: '',
              })}
            </p>
          )}
          <dl className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1">
            {CHOICES.filter(
              (c) => c !== 'manage' || candidate.kind !== 'unknown',
            ).map((c) => (
              <div key={c} className="contents">
                <dt>
                  <Button
                    size="sm"
                    className="w-full"
                    variant={c === 'manage' ? 'default' : 'outline'}
                    aria-pressed={c === 'manage' ? undefined : choice === c}
                    disabled={c === 'manage' && record.isPending}
                    onClick={() => {
                      if (c === 'manage') record.mutate(candidate.id)
                      else onChoose(c)
                    }}
                  >
                    {t(`adopt.choice.${c}`)}
                  </Button>
                </dt>
                <dd className="text-muted-foreground">
                  {t(`adopt.choice.changes.${c}`)}
                </dd>
              </div>
            ))}
          </dl>
        </div>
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
  const [choices, choose] = useLocalChoices()
  if (q.isPending) return <Skeleton className="h-40 w-full rounded-lg" />
  if (q.isError) {
    return (
      <Banner variant="critical" title={t('adopt.loadError')}>
        {q.error.message}
      </Banner>
    )
  }
  const found = q.data.candidates
  const isIgnored = (c: AdoptCandidate) =>
    !c.adopted && choices[c.id] === 'ignore'
  const shown = found.filter((c) => !isIgnored(c))
  const ignored = found.filter(isIgnored)
  const suggested = (choice: AdoptChoice) =>
    found.filter((c) => !c.adopted && c.suggestion === choice).length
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
      {!!q.data.unreadable && (
        <Banner
          variant="warning"
          title={t('adopt.unreadable', { n: q.data.unreadable })}
        />
      )}
      {found.length > 0 && (
        <p className="text-sm font-medium">
          {t('adopt.choice.summary', {
            found: found.length,
            manage: suggested('manage'),
            watch: suggested('watch'),
            ignore: suggested('ignore'),
          })}
        </p>
      )}
      {found.length === 0 ? (
        <EmptyState
          icon={<ServerGlassIcon className="size-6" />}
          title={t('adopt.empty')}
          description={t('adopt.emptyHint')}
        />
      ) : (
        shown.map((c) => (
          <CandidateCard
            key={c.id}
            candidate={c}
            choice={choices[c.id]}
            onChoose={(choice) => {
              choose(c.id, choice)
            }}
          />
        ))
      )}
      {ignored.length > 0 && (
        <div className="text-sm">
          <h3 className="font-medium">
            {t('adopt.choice.ignored', { n: ignored.length })}
          </h3>
          <ul className="mt-2 space-y-2">
            {ignored.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-2">
                <span className="break-all">{c.name}</span>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    choose(c.id, undefined)
                  }}
                >
                  {t('adopt.choice.restore')}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

// ref: f317293d8647
