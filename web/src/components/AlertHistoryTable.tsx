import { Fragment, useState } from 'react'
import { ListKeyboardHint } from '@/components/ListKeyboardHint'
import { useListKeyboard } from '../hooks/useListKeyboard'
import { useTranslation } from 'react-i18next'
import { Link, useRouter } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { AlertKindGuidance } from './AlertKindGuidance'
import { AlertKindIcon } from './AlertKindIcon'
import { AlertHistoryTools } from './AlertHistoryTools'
import { SilenceRuleMenu } from './SilenceRuleMenu'
import { filterAlertHistory } from '@/lib/alertHistory'
import { StatusShape } from './kit/StatusShape'
import type { StatusState } from './kit/tone'
import { alertKindLabel, isAlertKindCopyKind } from './alertKindCopy'
import {
  ChevronDownGlassIcon,
  ChevronRightGlassIcon,
  RestoreGlassIcon,
} from '@thesvg/ui-react'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import type { VariantProps } from 'class-variance-authority'
import { EmptyState } from '@/components/ui/empty-state'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { RecentChanges } from './RecentChanges'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LogsAroundLink } from './LogsAroundLink'
import { useAlertHistoryPages } from '../queries/alertNoise'
import type {
  AlertEventName,
  AlertOutcome,
  AlertHistoryEntry,
} from '../types/alertNoise'
import { formatDateTime } from '@/lib/formatDate'

const OUTCOME_VARIANT: Record<
  AlertOutcome,
  VariantProps<typeof badgeVariants>['variant']
> = {
  sent: 'success',
  silenced: 'muted',
  grouped: 'outline',
  inhibited: 'muted',
  failed: 'destructive',
  ratelimited: 'warning',
  flapping: 'warning',
  skipped: 'muted',
}

const OUTCOMES: AlertOutcome[] = [
  'sent',
  'silenced',
  'grouped',
  'inhibited',
  'failed',
  'ratelimited',
  'flapping',
  'skipped',
]

const EVENTS: AlertEventName[] = ['fired', 'resolved', 'flapping', 'flap_ended']

const ALL = 'all'

const EVENT_STATE: Record<AlertEventName, StatusState> = {
  fired: 'failed',
  resolved: 'healthy',
  flapping: 'degraded',
  flap_ended: 'stopped',
}

// Plain text when mounted without a router.
function AppName({ app }: { app: string }) {
  const router = useRouter({ warn: false }) as object | null
  if (!router) return app
  // Database rules record "database:name", which is not an app route.
  if (app.startsWith('database:')) {
    const name = app.slice('database:'.length)
    return (
      <Link
        to="/databases/$name"
        params={{ name }}
        className="text-foreground underline underline-offset-2"
      >
        {name}
      </Link>
    )
  }
  if (app.includes(':')) return app
  return (
    <Link
      to="/apps/$name"
      params={{ name: app }}
      className="text-foreground underline underline-offset-2"
    >
      {app}
    </Link>
  )
}

// The reason is in the row; this leads to where the channel can be tested or fixed.
function FailedChannelLink() {
  const router = useRouter({ warn: false }) as object | null
  const { t } = useTranslation('settings')
  if (!router) return null
  return (
    <Link
      to="/settings/notification-channels"
      className="block w-fit text-foreground underline underline-offset-2"
    >
      {t('deliveryLinks.checkChannel')}
    </Link>
  )
}

// Below md each row becomes a wrapped card: rule first, then chips and context.
const CARD_ROW =
  'max-md:flex max-md:flex-wrap max-md:items-center max-md:gap-x-3 max-md:gap-y-1.5 max-md:p-3'
const CARD_CELL = 'max-md:p-0 max-md:whitespace-normal'

function HistoryRow({ entry }: { entry: AlertHistoryEntry }) {
  const [open, setOpen] = useState(false)
  const { t: tKind } = useTranslation('observability')
  const detail = [entry.detail, entry.error].filter(Boolean).join(' - ')
  // Only apps have a change list and app logs to show.
  const canExpand =
    entry.event === 'fired' && Boolean(entry.app) && !entry.app?.includes(':')
  return (
    <Fragment>
      <TableRow className={CARD_ROW}>
        <TableCell
          className={`${CARD_CELL} whitespace-nowrap text-muted-foreground max-md:text-xs`}
        >
          {canExpand ? (
            <button
              type="button"
              aria-expanded={open}
              aria-label={
                open
                  ? tKind('alertHistory.hideChanged', { rule: entry.rule_name })
                  : tKind('alertHistory.showChanged', { rule: entry.rule_name })
              }
              onClick={() => {
                setOpen((v) => !v)
              }}
              className="mr-1 inline-flex size-5 items-center justify-center rounded text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60"
            >
              {open ? (
                <ChevronDownGlassIcon className="size-5" aria-hidden="true" />
              ) : (
                <ChevronRightGlassIcon className="size-5" aria-hidden="true" />
              )}
            </button>
          ) : null}
          {formatDateTime(new Date(entry.at))}
        </TableCell>
        <TableCell
          className={`${CARD_CELL} font-medium text-foreground max-md:order-first max-md:basis-full max-md:break-words`}
        >
          <span className="mr-2 inline-flex align-middle">
            <AlertKindIcon kind={entry.rule_kind} />
          </span>
          {entry.rule_name}
          <span className="ml-2 text-xs text-muted-foreground">
            <span title={entry.rule_kind}>
              {alertKindLabel(tKind, entry.rule_kind)}
            </span>
          </span>
          {isAlertKindCopyKind(entry.rule_kind) ? (
            <div className="mt-1 font-normal">
              <AlertKindGuidance kind={entry.rule_kind} />
            </div>
          ) : null}
        </TableCell>
        <TableCell
          className={`${CARD_CELL} text-muted-foreground max-md:text-xs`}
        >
          {entry.app ? <AppName app={entry.app} /> : '-'}
          {entry.node
            ? ` ${tKind('alertHistory.onNode', { node: entry.node })}`
            : ''}
        </TableCell>
        <TableCell className={`${CARD_CELL} max-md:order-first`}>
          <Badge variant={entry.event === 'fired' ? 'destructive' : 'outline'}>
            <StatusShape state={EVENT_STATE[entry.event]} />
            {entry.event.replace('_', ' ')}
          </Badge>
        </TableCell>
        <TableCell className={`${CARD_CELL} max-md:order-first`}>
          <Badge variant={OUTCOME_VARIANT[entry.outcome]}>
            {entry.outcome}
          </Badge>
        </TableCell>
        <TableCell
          className={`${CARD_CELL} text-xs text-muted-foreground max-md:basis-full`}
        >
          <TruncatedText
            text={detail || '-'}
            className="max-w-[22rem] max-md:max-w-full max-md:break-words max-md:whitespace-normal"
          />
          {entry.outcome === 'failed' && entry.channel_id ? (
            <FailedChannelLink />
          ) : null}
        </TableCell>
      </TableRow>
      {open && entry.app ? (
        <TableRow className="max-md:block">
          <TableCell
            colSpan={6}
            className="bg-muted/30 whitespace-normal max-md:block"
          >
            <div className="mb-2 flex flex-wrap items-center gap-3 text-xs">
              <LogsAroundLink app={entry.app} at={entry.at}>
                {tKind('logsAround', { app: entry.app })}
              </LogsAroundLink>
              <SilenceRuleMenu
                appName={entry.app}
                ruleId={entry.rule_id}
                ruleName={entry.rule_name}
                resourceId={entry.resource_id}
              />
            </div>
            <RecentChanges app={entry.app} until={entry.at} />
          </TableCell>
        </TableRow>
      ) : null}
    </Fragment>
  )
}

// Alert firings and what happened to each notification. Scoped to one
// app when app is set, global otherwise.
export function AlertHistoryTable({ app }: { app?: string }) {
  const { t } = useTranslation('settings')
  const { t: tObs } = useTranslation('observability')
  const [outcome, setOutcome] = useState<AlertOutcome | ''>('')
  const [event, setEvent] = useState<AlertEventName | ''>('')
  const [query, setQuery] = useState('')
  const { t: tInbox } = useTranslation('inbox')
  const {
    data,
    isLoading,
    error,
    hasNextPage,
    isFetchingNextPage,
    fetchNextPage,
  } = useAlertHistoryPages({ app, outcome, event })
  const entries = data?.pages.flat() ?? []
  const shown = filterAlertHistory(entries, query)
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()

  return (
    <section className="space-y-3" aria-label={t('alertHistoryLabel')}>
      <ListKeyboardHint open={hintOpen} onClose={closeHint} />
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={outcome === '' ? ALL : outcome}
          onValueChange={(v) => {
            setOutcome(v === ALL ? '' : (v as AlertOutcome))
          }}
        >
          <SelectTrigger
            className="w-44"
            aria-label={t('alertHistoryFilterOutcome')}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>
              {tObs('alertHistory.allOutcomes')}
            </SelectItem>
            {OUTCOMES.map((o) => (
              <SelectItem key={o} value={o}>
                {o}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={event === '' ? ALL : event}
          onValueChange={(v) => {
            setEvent(v === ALL ? '' : (v as AlertEventName))
          }}
        >
          <SelectTrigger
            className="w-44"
            aria-label={t('alertHistoryFilterEvent')}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>
              {tObs('alertHistory.allEvents')}
            </SelectItem>
            {EVENTS.map((e) => (
              <SelectItem key={e} value={e}>
                {e.replace('_', ' ')}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <AlertHistoryTools
          query={query}
          onQueryChange={setQuery}
          entries={shown}
          partial={Boolean(hasNextPage)}
        />
      </div>

      {isLoading ? (
        <TableSkeleton columnCount={6} rowCount={4} />
      ) : error && entries.length === 0 ? (
        <p className="text-sm text-destructive">{error.message}</p>
      ) : entries.length === 0 ? (
        <EmptyState
          icon={<RestoreGlassIcon className="size-6" />}
          title={t('alertHistoryEmptyTitle')}
          description={t('alertHistoryEmptyDescription')}
        />
      ) : shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {tInbox('historyTools.noMatch')}
        </p>
      ) : (
        <div
          ref={setListContainer}
          role="region"
          aria-label={t('tables.alertHistory')}
          tabIndex={0}
          className="overflow-x-auto rounded-lg border border-border focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <Table
            className="max-md:block"
            aria-label={t('a11y.tables.alertHistory', { ns: 'common' })}
          >
            <TableHeader className="max-md:sr-only">
              <TableRow>
                <TableHead>{tObs('alertHistory.time')}</TableHead>
                <TableHead>{tObs('alertHistory.rule')}</TableHead>
                <TableHead>{tObs('alertHistory.app')}</TableHead>
                <TableHead>{tObs('alertHistory.event')}</TableHead>
                <TableHead>{tObs('alertHistory.outcome')}</TableHead>
                <TableHead>{tObs('alertHistory.detail')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody className="max-md:block">
              {shown.map((entry) => (
                <HistoryRow key={entry.id} entry={entry} />
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      {error && entries.length > 0 ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      {hasNextPage ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={isFetchingNextPage}
          onClick={() => {
            void fetchNextPage()
          }}
        >
          {isFetchingNextPage
            ? t('alertHistoryLoadingOlder')
            : t('alertHistoryLoadOlder')}
        </Button>
      ) : null}
    </section>
  )
}
