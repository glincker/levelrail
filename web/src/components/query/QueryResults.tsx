import { formatTime } from '@/lib/formatDate'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { AllLogEntry } from '@/queries/logSearchAll'
import type { AccessSearchRow } from '@/queries/accessLogSearch'
import type { DnsQueryRecord } from '@/queries/querySurface'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'

function Table({
  label,
  heads,
  children,
}: {
  label: string
  heads: string[]
  children: ReactNode
}) {
  return (
    <div className="max-h-96 overflow-auto rounded-glinr-group border border-border">
      <table className="w-full text-left text-sm" aria-label={label}>
        <thead className="sticky top-0 bg-card text-muted-foreground">
          <tr>
            {heads.map((h) => (
              <th key={h} scope="col" className="px-3 py-1.5 font-medium">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-border">{children}</tbody>
      </table>
    </div>
  )
}

const CELL = 'px-3 py-1.5 align-top'
const MONO = 'font-mono text-xs break-all'

function time(iso: string) {
  return formatTime(iso)
}

export function LogRows({ rows }: { rows: AllLogEntry[] }) {
  const { t } = useTranslation('query')
  return (
    <Table
      label={t('results.logs')}
      heads={[t('col.time'), t('col.app'), t('col.level'), t('col.message')]}
    >
      {rows.map((r, i) => (
        <tr key={`${r.timestamp}-${i}`}>
          <td className={cn(CELL, 'whitespace-nowrap')}>{time(r.timestamp)}</td>
          <td className={CELL}>{r.app}</td>
          <td className={CELL}>{r.level ?? ''}</td>
          <td className={cn(CELL, MONO)}>{r.message}</td>
        </tr>
      ))}
    </Table>
  )
}

export function AccessRows({ rows }: { rows: AccessSearchRow[] }) {
  const { t } = useTranslation('query')
  return (
    <Table
      label={t('results.access')}
      heads={[
        t('col.time'),
        t('col.method'),
        t('col.path'),
        t('col.status'),
        t('col.duration'),
      ]}
    >
      {rows.map((r) => (
        <tr key={r.request_id || `${r.time}-${r.path}`}>
          <td className={cn(CELL, 'whitespace-nowrap')}>{time(r.time)}</td>
          <td className={CELL}>{r.method}</td>
          <td className={cn(CELL, MONO)}>{r.path}</td>
          <td className={cn(CELL, r.status >= 500 && TONE.danger.text)}>
            {r.status}
          </td>
          <td className={cn(CELL, 'whitespace-nowrap')}>{r.duration_ms} ms</td>
        </tr>
      ))}
    </Table>
  )
}

export function DnsRows({ rows }: { rows: DnsQueryRecord[] }) {
  const { t } = useTranslation('query')
  return (
    <Table
      label={t('results.dns')}
      heads={[
        t('col.time'),
        t('col.app'),
        t('col.name'),
        t('col.type'),
        t('col.rcode'),
      ]}
    >
      {rows.map((r, i) => (
        <tr key={`${r.time}-${r.qname}-${i}`}>
          <td className={cn(CELL, 'whitespace-nowrap')}>{time(r.time)}</td>
          <td className={CELL}>{r.app ?? ''}</td>
          <td className={cn(CELL, MONO)}>{r.qname}</td>
          <td className={CELL}>{r.qtype}</td>
          <td className={CELL}>{r.rcode}</td>
        </tr>
      ))}
    </Table>
  )
}

// ref: 9f06d2a349ea
