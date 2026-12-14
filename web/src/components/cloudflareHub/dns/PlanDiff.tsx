import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type {
  DnsImportResult,
  DnsRecord,
} from '../../../queries/cloudflareDnsEditor'

const summary = (r: DnsRecord) => `${r.type} ${r.name} ${r.content}`

// SVG attributes carry the widths so no inline style is needed.
function CountBar({
  create,
  update,
  remove,
}: Readonly<{ create: number; update: number; remove: number }>) {
  const total = create + update + remove
  if (total === 0) return null
  const w = (n: number) => (n / total) * 100
  return (
    <svg
      aria-hidden="true"
      className="h-2 w-full overflow-hidden rounded-full"
      preserveAspectRatio="none"
      viewBox="0 0 100 1"
    >
      <rect x={0} width={w(create)} height={1} className="fill-tone-success" />
      <rect
        x={w(create)}
        width={w(update)}
        height={1}
        className="fill-tone-info"
      />
      <rect
        x={w(create) + w(update)}
        width={w(remove)}
        height={1}
        className="fill-tone-danger"
      />
    </svg>
  )
}

function Group({
  label,
  variant,
  rows,
}: Readonly<{
  label: string
  variant: 'success' | 'info' | 'destructive'
  rows: { key: string; before?: string; after: string }[]
}>) {
  if (rows.length === 0) return null
  return (
    <section className="grid gap-1">
      <h3 className="flex items-center gap-2 text-xs font-medium">
        <Badge variant={variant}>{rows.length}</Badge>
        {label}
      </h3>
      <ul className="grid gap-0.5 font-mono text-xs">
        {rows.map((r) => (
          <li
            key={r.key}
            className="rounded-md bg-muted/60 px-2 py-1 break-all"
          >
            {r.before ? (
              <span className="text-muted-foreground line-through">
                {r.before}{' '}
              </span>
            ) : null}
            {r.after}
          </li>
        ))}
      </ul>
    </section>
  )
}

// Grouped create, update and delete rows with a bar showing the share of each.
export function PlanDiff({ result }: Readonly<{ result: DnsImportResult }>) {
  const { t } = useTranslation('cloudflareHub')
  const { create, update, delete: del } = result.plan
  const total = create.length + update.length + del.length
  return (
    <div className="grid gap-3" aria-live="polite">
      {total === 0 ? (
        <p className="text-sm text-muted-foreground">{t('dnsEd.noChanges')}</p>
      ) : (
        <CountBar
          create={create.length}
          update={update.length}
          remove={del.length}
        />
      )}
      <Group
        label={t('dnsEd.willCreate')}
        variant="success"
        rows={create.map((r) => ({
          key: `c-${r.type}-${r.name}-${r.content}`,
          after: summary(r),
        }))}
      />
      <Group
        label={t('dnsEd.willUpdate')}
        variant="info"
        rows={update.map((u) => ({
          key: `u-${u.after.id || u.before.id}`,
          before: summary(u.before),
          after: summary(u.after),
        }))}
      />
      <Group
        label={t('dnsEd.willDelete')}
        variant="destructive"
        rows={del.map((r) => ({ key: `d-${r.id}`, after: summary(r) }))}
      />
      {result.errors.length > 0 ? (
        <section className="grid gap-1">
          <h3 className="text-xs font-medium text-destructive">
            {t('dnsEd.importErrors')}
          </h3>
          <ul className="grid gap-0.5 text-xs">
            {result.errors.map((e) => (
              <li key={`${e.type}-${e.name}-${e.error}`}>
                <span className="font-mono">
                  {e.type} {e.name}
                </span>{' '}
                {e.error}
              </li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

// ref: 80c073e7546e
