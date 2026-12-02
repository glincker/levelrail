import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useKafkaView } from '../../queries/kafkaView'
import type { KafkaGroup, KafkaTopic } from '../../types/kafkaView'

// Plain-language label with the technical term in a tooltip.
function Term({
  term,
  children,
}: {
  term: 'partitions' | 'copies' | 'lag' | 'members' | 'outOfSync'
  children: string
}) {
  const { t } = useTranslation('jobs')
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            tabIndex={0}
            className="cursor-help underline decoration-dotted underline-offset-4"
          >
            {children}
          </span>
        }
      />
      <TooltipContent>{t(`kafka.term.${term}`)}</TooltipContent>
    </Tooltip>
  )
}

export default function KafkaViewPanel({ appName }: { appName: string }) {
  const { t } = useTranslation('jobs')
  const { data, isLoading, error } = useKafkaView(appName)

  const topicColumns: ResponsiveColumn<KafkaTopic>[] = [
    {
      id: 'topic',
      header: t('kafka.columns.topic'),
      primary: true,
      cell: (x) => (
        <span className="font-mono text-xs">
          {x.name}
          {x.internal ? (
            <Badge variant="muted" className="ml-2">
              {t('kafka.internal')}
            </Badge>
          ) : null}
        </span>
      ),
    },
    {
      id: 'partitions',
      header: <Term term="partitions">{t('kafka.columns.partitions')}</Term>,
      cell: (x) => <span className="text-xs">{x.partition_count}</span>,
    },
    {
      id: 'copies',
      header: <Term term="copies">{t('kafka.columns.copies')}</Term>,
      priority: 2,
      cell: (x) => <span className="text-xs">{x.replication_factor}</span>,
    },
    {
      id: 'health',
      header: <Term term="outOfSync">{t('kafka.columns.health')}</Term>,
      cell: (x) =>
        x.under_replicated_partitions > 0 || x.partitions_without_leader > 0 ? (
          <Badge variant="warning">
            {t('kafka.outOfSync', { count: x.under_replicated_partitions })}
          </Badge>
        ) : (
          <Badge variant="success">{t('kafka.healthy')}</Badge>
        ),
    },
  ]

  const groupColumns: ResponsiveColumn<KafkaGroup>[] = [
    {
      id: 'group',
      header: t('kafka.columns.group'),
      primary: true,
      cell: (x) => <span className="font-mono text-xs">{x.name}</span>,
    },
    {
      id: 'members',
      header: <Term term="members">{t('kafka.columns.members')}</Term>,
      cell: (x) => <span className="text-xs">{x.members}</span>,
    },
    {
      id: 'lag',
      header: <Term term="lag">{t('kafka.columns.lag')}</Term>,
      cell: (x) => (
        <span className="text-xs">
          {x.total_lag}
          {x.lag_unknown ? ` ${t('kafka.lagPartial')}` : ''}
        </span>
      ),
    },
  ]

  return (
    <section
      className="rounded-lg border border-border p-4"
      aria-labelledby="kafka-view-title"
    >
      <h2
        id="kafka-view-title"
        className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground"
      >
        {t('kafka.title')}
      </h2>
      <p className="mt-1 max-w-2xl text-xs text-muted-foreground">
        {t('kafka.summary')}
      </p>
      <div className="mt-3 space-y-4">
        {isLoading ? (
          <div role="status" aria-live="polite" className="space-y-2">
            <p className="text-sm text-muted-foreground">
              {t('kafka.loading')}
            </p>
            <TableSkeleton columnCount={4} rowCount={2} />
          </div>
        ) : error ? (
          <p role="alert" className="text-sm text-muted-foreground">
            {t('kafka.unavailable')}
          </p>
        ) : data ? (
          <>
            {data.topics_error ? (
              <p role="alert" className="text-sm text-muted-foreground">
                {t('kafka.topicsUnavailable')}
              </p>
            ) : data.topics.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('kafka.noTopics')}
              </p>
            ) : (
              <ResponsiveTable
                rows={data.topics}
                columns={topicColumns}
                getRowId={(x) => x.name}
                ariaLabel={t('kafka.topicsTitle')}
              />
            )}
            {data.groups_error ? (
              <p role="alert" className="text-sm text-muted-foreground">
                {t('kafka.groupsUnavailable')}
              </p>
            ) : data.groups.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('kafka.noGroups')}
              </p>
            ) : (
              <ResponsiveTable
                rows={data.groups}
                columns={groupColumns}
                getRowId={(x) => x.name}
                ariaLabel={t('kafka.groupsTitle')}
              />
            )}
            {data.truncated ? (
              <p className="text-xs text-muted-foreground">
                {t('kafka.truncated')}
              </p>
            ) : null}
          </>
        ) : null}
      </div>
    </section>
  )
}
