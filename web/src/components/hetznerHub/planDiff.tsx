import type {
  HetznerFirewall,
  HetznerItem,
  HetznerPlan,
  HetznerRule,
  ServerVerb,
} from '@/queries/hetznerHub'
import { DIFF_LIST, ruleKey, ruleText, type T } from './hetznerFormat'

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

export function ServerActionDiff({
  plan,
  verb,
  t,
}: Readonly<{ plan: HetznerPlan; verb: ServerVerb; t: T }>) {
  const current = plan.current as HetznerItem
  return (
    <dl className={DIFF_LIST}>
      <Row label={t('plan.action')} to={t(`verb.${verb}`)} />
      <Row
        label={t('col.status')}
        from={current.status}
        to={t(`expect.${verb}`)}
      />
    </dl>
  )
}

export function DeleteDiff({ plan, t }: Readonly<{ plan: HetznerPlan; t: T }>) {
  const current = plan.current as HetznerItem
  return (
    <dl className={DIFF_LIST}>
      <Row
        label={t('plan.server')}
        from={current.name}
        to={t('plan.deleted')}
      />
      <Row label={t('col.status')} from={current.status} to={t('plan.gone')} />
    </dl>
  )
}

export function LabelsDiff({ plan, t }: Readonly<{ plan: HetznerPlan; t: T }>) {
  const before = (plan.current as HetznerItem).labels ?? {}
  const after = (plan.change as { labels: Record<string, string> }).labels
  const keys = [...new Set([...Object.keys(before), ...Object.keys(after)])]
  const rows = keys.filter((k) => before[k] !== after[k])
  if (rows.length === 0)
    return <p className="text-xs text-muted-foreground">{t('plan.noChange')}</p>
  return (
    <dl className={DIFF_LIST}>
      {rows.map((k) => (
        <Row
          key={k}
          label={k}
          from={before[k] === undefined ? undefined : `${before[k]}`}
          to={after[k] === undefined ? t('plan.removed') : `${after[k]}`}
        />
      ))}
    </dl>
  )
}

export function RulesDiff({ plan, t }: Readonly<{ plan: HetznerPlan; t: T }>) {
  const before = (plan.current as HetznerFirewall).rules ?? []
  const after = (plan.change as { rules: HetznerRule[] }).rules
  const kept = new Set(after.map(ruleKey))
  const had = new Set(before.map(ruleKey))
  const removed = before.filter((r) => !kept.has(ruleKey(r)))
  const added = after.filter((r) => !had.has(ruleKey(r)))
  if (removed.length + added.length === 0)
    return <p className="text-xs text-muted-foreground">{t('plan.noChange')}</p>
  return (
    <ul
      aria-label={t('plan.rulesDiff')}
      className="grid gap-1 rounded-lg bg-muted p-3 font-mono text-xs"
    >
      {removed.map((r) => (
        <li key={`-${ruleKey(r)}`} className="text-tone-danger">
          <span aria-hidden="true">- </span>
          <span className="sr-only">{t('plan.removed')}: </span>
          {ruleText(r, t)}
        </li>
      ))}
      {added.map((r) => (
        <li key={`+${ruleKey(r)}`} className="text-tone-success">
          <span aria-hidden="true">+ </span>
          <span className="sr-only">{t('plan.added')}: </span>
          {ruleText(r, t)}
        </li>
      ))}
    </ul>
  )
}

// ref: e277f0a56b49
