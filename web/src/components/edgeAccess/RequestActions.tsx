import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { copyText } from '@/lib/clipboard'
import { requestLogWindow } from '../../lib/requestLogWindow'
import type { AccessRecord } from '../../types/edgeAccess'

const ACTION =
  'rounded-sm underline underline-offset-4 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring'

/** RequestActions jumps from one edge request to its logs, trace and id. */
export function RequestActions({
  app,
  record,
}: {
  app: string
  record: AccessRecord
}) {
  const { t } = useTranslation('edgeAccess')
  const [copied, setCopied] = useState(false)
  const target = `${record.method} ${record.path}`
  return (
    <span className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
      <Link
        to="/apps/$name/logs"
        params={{ name: app }}
        search={{ tab: 'search', ...requestLogWindow(record) }}
        aria-label={t('actions.logsFor', { request: target })}
        className={ACTION}
      >
        {t('actions.logs')}
      </Link>
      {record.trace_id ? (
        <Link
          to="/apps/$name/traces"
          params={{ name: app }}
          search={{ trace: record.trace_id }}
          aria-label={t('actions.traceFor', { request: target })}
          className={ACTION}
        >
          {t('actions.trace')}
        </Link>
      ) : null}
      <button
        type="button"
        className={ACTION}
        onClick={() => {
          void copyText(record.request_id, () => {
            setCopied(true)
          })
        }}
      >
        <span aria-live="polite">
          {copied ? t('actions.copied') : t('actions.copyId')}
        </span>
      </button>
    </span>
  )
}
