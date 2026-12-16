import type { HubPlan, HubT } from '@/components/hubWrite/HubWriteFlow'
import type { DoRecord, DoRuleChange } from '@/queries/digitaloceanHub'
import { DIFF_LIST, ruleText } from './doFormat'

function Row({
  label,
  from,
  to,
}: Readonly<{ label: string; from?: string; to: string }>) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 flex-wrap items-baseline gap-x-2 break-all">
        {from ? (
          <>
            <span>{from}</span>
            <span aria-hidden="true" className="text-muted-foreground">
              {'>'}
            </span>
          </>
        ) : null}
        <span className="font-medium">{to}</span>
      </dd>
    </>
  )
}

const asItem = (v: unknown) => v as { name?: string; status?: string }

export function ActionDiff({
  plan,
  label,
  expect,
  t,
}: Readonly<{ plan: HubPlan; label: string; expect?: string; t: HubT }>) {
  const current = asItem(plan.current)
  return (
    <dl className={DIFF_LIST}>
      <Row label={t('plan.action')} to={label} />
      {expect ? (
        <Row label={t('col.status')} from={current.status} to={expect} />
      ) : null}
    </dl>
  )
}

export function TagsDiff({ plan, t }: Readonly<{ plan: HubPlan; t: HubT }>) {
  const c = plan.change as { add?: string[]; remove?: string[] }
  const add = c.add ?? []
  const remove = c.remove ?? []
  if (add.length + remove.length === 0)
    return <p className="text-xs text-muted-foreground">{t('plan.noChange')}</p>
  return (
    <dl className={DIFF_LIST}>
      {remove.map((x) => (
        <Row key={`-${x}`} label={x} from={x} to={t('plan.removed')} />
      ))}
      {add.map((x) => (
        <Row key={`+${x}`} label={x} to={t('plan.added')} />
      ))}
    </dl>
  )
}

export function RulesDiff({ plan, t }: Readonly<{ plan: HubPlan; t: HubT }>) {
  const c = plan.change as { added?: DoRuleChange[]; removed?: DoRuleChange[] }
  const added = c.added ?? []
  const removed = c.removed ?? []
  if (added.length + removed.length === 0)
    return <p className="text-xs text-muted-foreground">{t('plan.noChange')}</p>
  return (
    <ul
      aria-label={t('plan.rulesDiff')}
      className="grid gap-1 rounded-lg bg-muted p-3 font-mono text-xs"
    >
      {removed.map((r, i) => (
        <li key={`-${i}`} className="text-tone-danger">
          <span aria-hidden="true">- </span>
          <span className="sr-only">{t('plan.removed')}: </span>
          {ruleText(r.rule, r.direction, t)}
        </li>
      ))}
      {added.map((r, i) => (
        <li key={`+${i}`} className="text-tone-success">
          <span aria-hidden="true">+ </span>
          <span className="sr-only">{t('plan.added')}: </span>
          {ruleText(r.rule, r.direction, t)}
        </li>
      ))}
    </ul>
  )
}

const FIELDS = [
  'type',
  'name',
  'data',
  'ttl',
  'priority',
  'port',
  'weight',
  'flags',
  'tag',
] as const

const show = (v: string | number | undefined) =>
  v === undefined || v === '' ? undefined : String(v)

export function RecordDiff({ plan, t }: Readonly<{ plan: HubPlan; t: HubT }>) {
  const c = plan.change as { record?: DoRecord; delete?: boolean }
  const before = (plan.current ?? null) as DoRecord | null
  if (c.delete && before) {
    return (
      <dl className={DIFF_LIST}>
        <Row
          label={t('plan.record')}
          from={`${before.type} ${before.name} ${before.data}`}
          to={t('plan.deleted')}
        />
      </dl>
    )
  }
  const after = c.record
  if (!after) return null
  const rows = FIELDS.filter((f) => show(before?.[f]) !== show(after[f]))
  if (rows.length === 0)
    return <p className="text-xs text-muted-foreground">{t('plan.noChange')}</p>
  return (
    <dl className={DIFF_LIST}>
      {rows.map((f) => (
        <Row
          key={f}
          label={t(`record.${f}`)}
          from={show(before?.[f])}
          to={show(after[f]) ?? '-'}
        />
      ))}
    </dl>
  )
}

// ref: a734d522a3f5
