import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BellRingGlassIcon,
  ChevronDownGlassIcon,
  ChevronRightGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ApiError } from '../lib/apiError'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useAlertHistory } from '../queries/alertNoise'
import type { AlertHistoryEntry } from '../types/alertNoise'
import { RecentChanges } from './RecentChanges'
import { SilenceRuleMenu } from './SilenceRuleMenu'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'

const ROW_CAP = 5
// Statuses meaning alerting is off or not allowed here, not a broken load.
const UNAVAILABLE = [401, 403, 404, 501, 503]

function AlertRow({ entry }: { entry: AlertHistoryEntry }) {
  const [open, setOpen] = useState(false)
  const { t } = useTranslation('alertUi')
  return (
    <div className="py-2 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-start gap-1">
          {entry.app ? (
            <button
              type="button"
              aria-expanded={open}
              aria-label={t(open ? 'recent.hide' : 'recent.show', {
                name: entry.rule_name,
              })}
              onClick={() => {
                setOpen((v) => !v)
              }}
              className="mt-0.5 inline-flex size-5 shrink-0 max-sm:-m-1.5 max-sm:size-8 items-center justify-center rounded text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60"
            >
              {open ? (
                <ChevronDownGlassIcon className="size-5" aria-hidden="true" />
              ) : (
                <ChevronRightGlassIcon className="size-5" aria-hidden="true" />
              )}
            </button>
          ) : null}
          <div className="min-w-0">
            <TruncatedText
              as="p"
              text={entry.rule_name}
              className="truncate text-sm font-medium text-foreground"
            />
            <p className="text-xs text-muted-foreground">
              {entry.app ?? t('recent.platform')} &middot;{' '}
              {formatDateTime(new Date(entry.at))}
            </p>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Badge
            variant={
              entry.outcome === 'sent'
                ? 'success'
                : entry.outcome === 'failed'
                  ? 'destructive'
                  : 'muted'
            }
          >
            {t(`recent.outcome.${entry.outcome}`)}
          </Badge>
          {entry.app ? (
            <SilenceRuleMenu
              appName={entry.app}
              ruleId={entry.rule_id}
              ruleName={entry.rule_name}
              resourceId={entry.resource_id}
            />
          ) : null}
        </div>
      </div>
      {open && entry.app ? (
        <RecentChanges
          app={entry.app}
          until={entry.at}
          className="mt-2 rounded-lg bg-muted/30 p-3"
        />
      ) : null}
    </div>
  )
}

// Dashboard panel of the latest firings, each with the quick silence
// action and an expandable "what changed" block. Renders nothing when
// alerting is unavailable or nothing has fired: an empty panel on every
// dashboard load is noise.
export function RecentAlertsCard() {
  const { t } = useTranslation('alertUi')
  const { t: tInbox } = useTranslation('inbox')
  const { data, error, refetch } = useAlertHistory({
    event: 'fired',
    limit: ROW_CAP,
    scoped: true,
  })
  const failure =
    !data &&
    error &&
    !(error instanceof ApiError && UNAVAILABLE.includes(error.status))
      ? error
      : null
  if (!failure && (!data || data.length === 0)) {
    return null
  }

  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle className="flex items-center gap-1.5 text-sm">
          <BellRingGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          {t('recent.title')}
          <Link
            to="/alerts"
            className="ml-auto text-xs font-normal text-muted-foreground hover:text-foreground max-sm:-my-1.5 max-sm:inline-flex max-sm:min-h-8 max-sm:items-center"
          >
            {t('recent.history')}
          </Link>
        </CardTitle>
      </CardHeader>
      <CardContent className="divide-y divide-border">
        {failure ? (
          <div
            role="alert"
            className="flex flex-wrap items-center justify-between gap-2"
          >
            <p className="text-sm text-destructive">{failure.message}</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void refetch()}
            >
              {tInbox('retry')}
            </Button>
          </div>
        ) : (
          data?.map((entry) => <AlertRow key={entry.id} entry={entry} />)
        )}
      </CardContent>
    </Card>
  )
}
