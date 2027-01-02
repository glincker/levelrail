import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { formatDateTime } from '@/lib/formatDate'
import {
  useBoxLogs,
  type InstaboxBox,
  type InstaboxLogs,
} from '../../queries/instabox'
import { BoxStateBadge } from './SandboxBadge'
import { plainText } from './shellText'

function Logs({ logs }: { logs: InstaboxLogs }) {
  const t = useUntypedNamespaceT('instabox')
  const text = plainText(logs.console)
  return (
    <>
      <section className="space-y-2">
        <h3 className="text-sm font-medium">{t('logs.console')}</h3>
        {logs.console_unavailable ? (
          <p className="text-sm text-muted-foreground">
            {t('logs.unavailable', {
              reason: plainText(logs.console_unavailable),
            })}
          </p>
        ) : text.trim() ? (
          <>
            {logs.console_truncated ? (
              <p className="text-sm text-muted-foreground">
                {t('logs.truncated')}
              </p>
            ) : null}
            <pre
              tabIndex={0}
              aria-label={t('logs.console')}
              className="max-h-80 overflow-auto rounded-element border border-border bg-zinc-50 p-3 font-mono text-xs break-words whitespace-pre-wrap dark:bg-zinc-950"
            >
              {text}
            </pre>
          </>
        ) : (
          <p className="text-sm text-muted-foreground">{t('logs.empty')}</p>
        )}
      </section>
      {logs.operations.length > 0 ? (
        <section className="space-y-2">
          <h3 className="text-sm font-medium">{t('logs.history')}</h3>
          <ul className="space-y-2 text-sm">
            {logs.operations.map((op, index) => (
              <li
                key={`${op.created_at}-${op.type}-${String(index)}`}
                className="flex flex-wrap items-center gap-x-3 gap-y-1"
              >
                <span className="font-medium">{op.type}</span>
                <span className="text-muted-foreground">{op.state}</span>
                {op.error_code ? (
                  <span className="font-mono text-xs break-all text-destructive">
                    {op.error_code}
                  </span>
                ) : null}
                <span className="ml-auto text-muted-foreground tabular-nums">
                  {op.created_at ? formatDateTime(op.created_at) : ''}
                </span>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </>
  )
}

export default function BoxLogsDialog({
  account,
  box,
  onClose,
}: {
  account: string
  box: InstaboxBox
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const logs = useBoxLogs(account, box.id, !box.managed)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('logs.title', { name: box.name })}
      subtitle={t('logs.subtitle')}
    >
      <div className="space-y-5">
        <BoxStateBadge state={logs.data?.state ?? box.state} />
        {logs.isPending ? (
          <div role="status" aria-label={t('loading')}>
            <TableSkeleton columnCount={1} rowCount={4} />
          </div>
        ) : null}
        {logs.error ? (
          <p role="alert" className="text-sm break-words text-destructive">
            {logs.error.message}
          </p>
        ) : null}
        {logs.data ? <Logs logs={logs.data} /> : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('close')}
        </Button>
        <Button
          type="button"
          disabled={logs.isFetching}
          onClick={() => void logs.refetch()}
        >
          <RefreshCwGlassIcon aria-hidden="true" />
          {t('logs.refresh')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 8f093ac2ee61
