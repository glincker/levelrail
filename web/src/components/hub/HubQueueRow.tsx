import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { StatusPill } from '@/components/kit'
import { formatDurationMs } from '../../lib/deployDuration'
import { formatAbsolute } from '../../lib/dateFormat'
import type { HubQueueItem } from '../../queries/hubQueue'
import { HubLogsLink } from './HubLogsLink'
import { TruncatedText } from '@/components/ui/TruncatedText'

const LINK =
  'min-w-0 truncate rounded text-sm font-medium hover:underline focus-visible:ring-2 focus-visible:ring-ring'

function WorkLink({ item }: Readonly<{ item: HubQueueItem }>) {
  if (item.run_id) {
    return (
      <Link
        to="/apps/$name/pipelines/runs/$runId"
        params={{ name: item.app, runId: item.run_id }}
        className={LINK}
      >
        {item.app}
      </Link>
    )
  }
  if (item.deploy_id) {
    return (
      <Link
        to="/apps/$name/deploys/$deployId/logs"
        params={{ name: item.app, deployId: item.deploy_id }}
        className={LINK}
      >
        {item.app}
      </Link>
    )
  }
  return (
    <TruncatedText
      as="span"
      text={item.app}
      className="truncate text-sm font-medium"
    />
  )
}

export function HubQueueRow({
  item,
  onCancel,
}: Readonly<{ item: HubQueueItem; onCancel: (item: HubQueueItem) => void }>) {
  const { t } = useTranslation('hub')
  const blocker = item.blocker
  const waiting = item.state === 'waiting'
  return (
    <li
      data-testid="hub-queue-row"
      className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-border px-3 py-2 last:border-b-0"
    >
      <StatusPill
        size="sm"
        tone={waiting ? 'warning' : 'info'}
        live={!waiting}
        label={t(`queue.state.${item.state}`)}
      />
      <WorkLink item={item} />
      {item.title ? (
        <TruncatedText
          as="span"
          text={item.title}
          className="truncate text-sm text-muted-foreground"
        />
      ) : null}
      <Badge variant="outline">{t(`queue.type.${item.kind}`)}</Badge>
      {blocker ? (
        <span className="text-xs">
          {t(`queue.blocker.${blocker.code}`, { defaultValue: blocker.code })}
          {blocker.deploy_id ? ` (${blocker.deploy_id})` : ''}
          {blocker.until
            ? ` ${t('queue.until', { time: formatAbsolute(new Date(blocker.until)) })}`
            : ''}
        </span>
      ) : null}
      {item.runner ? (
        <span className="text-xs text-muted-foreground">
          {t('ranOn', { node: item.runner })}
        </span>
      ) : null}
      <span className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
        <span title={formatAbsolute(new Date(item.since))}>
          {formatDurationMs(item.age_seconds * 1000)}
        </span>
        <HubLogsLink
          app={item.app}
          deployId={item.deploy_id}
          runId={item.run_id}
        />
        {item.can_cancel ? (
          <Button
            type="button"
            variant="outline"
            size="xs"
            writeAction
            onClick={() => {
              onCancel(item)
            }}
          >
            {t('queue.cancel')}
            <span className="sr-only">{item.app}</span>
          </Button>
        ) : null}
      </span>
    </li>
  )
}

// ref: 7fc9adb1590b
