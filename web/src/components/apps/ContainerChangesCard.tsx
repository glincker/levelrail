import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  LoaderGlassIcon,
  RotateCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { SectionCard } from '@/components/ui/section-card'
import { Skeleton } from '@/components/ui/skeleton'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { ApiError, isDemoFinalError } from '../../lib/apiError'
import { formatTime } from '../../lib/formatDate'
import { appDetailQueryOptions } from '../../queries/apps'
import { useContainerChanges } from '../../queries/containerChanges'
import type { AppDetail } from '../../types/appDetail'
import type {
  AppContainerChanges,
  ContainerChangeEntry,
  ContainerChangesReport,
  ContainerChangesStatus,
} from '../../types/containerChanges'
import { useAppPower } from './useAppPower'
import { useAbilities } from '@/hooks/useAbilities'

// File names come from inside the container: show control and bidi characters
// as escapes so a crafted name cannot disguise itself.
function visiblePath(path: string): string {
  return path.replace(
    /[\p{Cc}\p{Cf}]/gu,
    (ch) => `\\u{${(ch.codePointAt(0) ?? 0).toString(16)}}`,
  )
}

function effectiveStatus(data: AppContainerChanges): ContainerChangesStatus {
  if (data.status === 'suspicious') return 'suspicious'
  const partial = data.unchecked > 0 || data.containers.some((c) => c.truncated)
  return partial ? 'incomplete' : data.status
}

function EntryList({ entries }: { entries: ContainerChangeEntry[] }) {
  const { t } = useTranslation('appContainers')
  return (
    <ul className="max-h-80 divide-y overflow-y-auto">
      {entries.map((e) => (
        <li key={e.path} className="flex flex-wrap items-center gap-1.5 py-1">
          <Badge variant="muted">{t(`changes.kind.${e.kind}`)}</Badge>
          <code className="min-w-0 flex-1 basis-48 break-all text-xs">
            {visiblePath(e.path)}
          </code>
          {e.reasons.map((r) => (
            <Badge key={r} variant="destructive">
              {t(`changes.reason.${r}`, { defaultValue: r })}
            </Badge>
          ))}
        </li>
      ))}
    </ul>
  )
}

function ContainerResult({ report }: { report: ContainerChangesReport }) {
  const { t } = useTranslation('appContainers')
  const flagged = report.entries.filter((e) => e.suspicious)
  const rest = report.entries.filter((e) => !e.suspicious)
  return (
    <section aria-label={report.name} className="space-y-1.5 border-t pt-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <h3 className="mr-1 font-mono text-sm">{report.name}</h3>
        <Badge variant="outline">
          {t('changes.total', { count: report.total })}
        </Badge>
        {report.noise > 0 ? (
          <Badge variant="muted">
            {t('changes.noise', { count: report.noise })}
          </Badge>
        ) : null}
        {report.unchecked > 0 ? (
          <Badge variant="warning">
            {t('changes.unchecked', { count: report.unchecked })}
          </Badge>
        ) : null}
        {report.omitted > 0 ? (
          <Badge variant="warning">
            {t('changes.omitted', { count: report.omitted })}
          </Badge>
        ) : null}
        {report.truncated ? (
          <Badge variant="warning">{t('changes.truncated')}</Badge>
        ) : null}
      </div>
      {flagged.length > 0 ? <EntryList entries={flagged} /> : null}
      {rest.length > 0 ? (
        <InlineDisclosure summary={t('changes.other', { count: rest.length })}>
          <EntryList entries={rest} />
        </InlineDisclosure>
      ) : null}
    </section>
  )
}

function RestartButton({ app }: { app: AppDetail }) {
  const { t } = useTranslation('appContainers')
  const power = useAppPower(app)
  const busy = power.restarting || power.slowRestart
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={power.restarting}
        // ask() ignores the per-browser skip: this restart discards evidence.
        onClick={() => {
          power.ask('restart')
        }}
      >
        <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
        {busy ? power.restartLabel : t('changes.restart')}
      </Button>
      {power.confirmDialog}
    </>
  )
}

function Summary({ name, data }: { name: string; data: AppContainerChanges }) {
  const { t } = useTranslation('appContainers')
  const status = effectiveStatus(data)
  const { data: app } = useQuery({
    ...appDetailQueryOptions(name),
    enabled: status === 'suspicious',
  })
  const partial = data.unchecked > 0 || data.containers.some((c) => c.truncated)

  if (status === 'suspicious') {
    return (
      <Alert variant="danger">
        <TriangleAlertGlassIcon aria-hidden="true" />
        <AlertTitle>
          {t('changes.flagged', { count: data.suspicious })}
        </AlertTitle>
        <AlertDescription className="space-y-2">
          <p>{t('changes.investigate')}</p>
          {partial ? <p>{t('changes.incompleteBody')}</p> : null}
          {app ? <RestartButton app={app} /> : null}
        </AlertDescription>
      </Alert>
    )
  }
  const incomplete = status === 'incomplete'
  return (
    <Alert variant={incomplete ? 'warning' : 'info'}>
      <AlertTitle>
        {t(incomplete ? 'changes.incompleteTitle' : 'changes.nothingTitle')}
      </AlertTitle>
      <AlertDescription>
        {t(incomplete ? 'changes.incompleteBody' : 'changes.nothingBody')}
      </AlertDescription>
    </Alert>
  )
}

function Failure({ error }: { error: Error }) {
  const { t } = useTranslation('appContainers')
  if (error instanceof ApiError && !isDemoFinalError(error)) {
    const key =
      error.status === 409 && error.message.includes('no running container')
        ? 'changes.noRunning'
        : error.status === 501 && error.message.includes('remote nodes')
          ? 'changes.remote'
          : null
    if (key) {
      return (
        <Alert variant="info">
          <AlertDescription>{t(key)}</AlertDescription>
        </Alert>
      )
    }
  }
  return <ApiErrorAlert error={error} />
}

/** On-demand view of files the running containers changed since their image. */
export function ContainerChangesCard({
  name,
  containerIds,
}: {
  name: string
  /** Live replica ids, to spot a result that outlived its containers. */
  containerIds: string[]
}) {
  const { t } = useTranslation('appContainers')
  const { data, error, isFetching, refetch, dataUpdatedAt } =
    useContainerChanges(name)
  const { can } = useAbilities()
  const checked = data !== undefined || error !== null
  const replaced = data?.containers.some((c) => !containerIds.includes(c.id))

  let body = null
  if (isFetching) {
    body = (
      <div role="status" aria-label={t('changes.checking')}>
        <Skeleton className="h-16 w-full" />
      </div>
    )
  } else if (error) {
    body = <Failure error={error} />
  } else if (data) {
    body = (
      <div className="space-y-3">
        {replaced ? (
          <Alert variant="warning">
            <AlertDescription>{t('changes.replaced')}</AlertDescription>
          </Alert>
        ) : null}
        <Summary name={name} data={data} />
        {data.containers.map((c) => (
          <ContainerResult key={c.id} report={c} />
        ))}
        <p className="text-xs text-muted-foreground">
          {t('changes.checkedAt', {
            time: formatTime(dataUpdatedAt),
          })}
        </p>
      </div>
    )
  }

  return (
    <SectionCard
      title={t('changes.title')}
      description={t('changes.description')}
      actions={
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={isFetching || !can('read:sensitive')}
          onClick={() => {
            void refetch()
          }}
        >
          {isFetching ? (
            <LoaderGlassIcon
              size="1.4em"
              aria-hidden="true"
              className="animate-spin motion-reduce:animate-none"
            />
          ) : null}
          {t(checked ? 'changes.again' : 'changes.check')}
        </Button>
      }
    >
      {body}
    </SectionCard>
  )
}

// ref: 166b003d0619
