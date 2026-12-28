import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  IacChange,
  IacFieldChange,
  IacItemResult,
  IacPlan,
} from '../queries/iac'
import { CodeBlock } from '@/components/ui/code-block'
import { labelOf } from '../lib/labelOf'
import { isIacPlanCode } from '../lib/iacPlanCodes'
import { IacCodeBadge } from './iac/IacCodeBadge'

const IacEstimateCard = lazy(() => import('./iac/IacEstimateCard'))

const actionStyle: Record<string, string> = {
  create: 'text-glinr-code-added',
  update: 'text-glinr-code-log-warn',
  delete: 'text-glinr-code-removed',
  error: 'text-glinr-code-removed',
  noop: 'text-muted-foreground',
}

const actionMark: Record<string, string> = {
  create: '+',
  update: '~',
  delete: '-',
  error: '!',
  noop: ' ',
}

function fieldText(f: IacFieldChange, keptNote: string): string {
  switch (f.op) {
    case 'add':
      return `+ ${f.path}: ${f.new ?? ''}`
    case 'remove':
      return `- ${f.path}: ${f.old ?? ''}`
    case 'keep':
      return `= ${f.path} (${keptNote})`
    default:
      return `~ ${f.path}: ${f.old ?? ''} -> ${f.new ?? ''}`
  }
}

function changeKey(c: IacChange): string {
  return [c.kind, c.scope, c.name].filter(Boolean).join('/')
}

// Mirrors the server's warning prefix, so an unchanged app still names its ignored keys.
function hasIgnoredFields(warnings?: string[]): boolean {
  return !!warnings?.some((w) => w.startsWith('ignored, apply does not manage'))
}

export function IacSummaryLine({ plan }: { plan: IacPlan }) {
  const { t } = useTranslation('settingsIac')
  const s = plan.summary
  return (
    <p className="text-sm text-foreground">
      {t(s.error > 0 ? 'iacPlan.summaryErrors' : 'iacPlan.summary', {
        create: s.create,
        update: s.update,
        delete: s.delete,
        noop: s.noop,
        error: s.error,
      })}
    </p>
  )
}

function CodeHint({ code }: { code: string }) {
  const { t } = useTranslation('settingsIac')
  // An unknown code shows only the raw badge.
  return (
    <div className="mt-1 flex flex-wrap items-baseline gap-x-2 gap-y-1 text-sm">
      <IacCodeBadge code={code} />
      {isIacPlanCode(code) ? (
        <>
          <span className="text-foreground">
            {t(`iacPlan.codes.${code}.message`)}
          </span>
          <span className="text-muted-foreground">
            {t('iacPlan.fix', { hint: t(`iacPlan.codes.${code}.fix`) })}
          </span>
        </>
      ) : null}
    </div>
  )
}

function ChangeRow({ change }: { change: IacChange }) {
  const { t } = useTranslation('settingsIac')
  return (
    <li className="rounded-md border border-border p-3">
      <div className="flex flex-wrap items-baseline gap-2 font-mono text-sm">
        <span className={labelOf(actionStyle, change.action)}>
          {Object.hasOwn(actionMark, change.action)
            ? actionMark[change.action]
            : '?'}
        </span>
        <span
          className={`rounded border px-1.5 text-xs ${labelOf(actionStyle, change.action)}`}
        >
          {t(`iacStudio.planAction.${change.action}`, {
            defaultValue: change.action,
          })}
        </span>
        <span className="text-foreground">{changeKey(change)}</span>
        {change.file ? (
          <span className="text-xs text-muted-foreground">
            {change.file}:{change.line}
          </span>
        ) : null}
        {change.denied ? (
          <span className="text-xs text-glinr-code-removed">
            {t('iacPlan.denied')}
          </span>
        ) : null}
      </div>
      {change.code ? <CodeHint code={change.code} /> : null}
      {change.reason ? (
        <p className="mt-1 text-sm text-glinr-code-removed">{change.reason}</p>
      ) : null}
      {change.fields?.length || change.kept?.length ? (
        <CodeBlock
          className="mt-2"
          code={[...(change.fields ?? []), ...(change.kept ?? [])]
            .map((f) => fieldText(f, t('iacPlan.keptNote')))
            .join('\n')}
          language="diff"
          wrap
        />
      ) : null}
      {change.warnings?.map((w) => (
        <p key={w} className="mt-1 text-xs text-amber-700 dark:text-amber-400">
          {t('iacPlan.warning', { message: w })}
        </p>
      ))}
    </li>
  )
}

export function IacPlanView({ plan }: { plan: IacPlan }) {
  const { t } = useTranslation('settingsIac')
  const shown = plan.changes.filter(
    (c) => c.action !== 'noop' || hasIgnoredFields(c.warnings),
  )
  return (
    <div className="space-y-3">
      <IacSummaryLine plan={plan} />
      {plan.estimate ? (
        <Suspense fallback={null}>
          <IacEstimateCard estimate={plan.estimate} />
        </Suspense>
      ) : null}
      {shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('iacPlan.matches')}</p>
      ) : (
        <ul className="space-y-2">
          {shown.map((c) => (
            <ChangeRow key={changeKey(c) + c.action} change={c} />
          ))}
        </ul>
      )}
    </div>
  )
}

const statusStyle: Record<string, string> = {
  applied: 'text-glinr-code-added',
  failed: 'text-glinr-code-removed',
  denied: 'text-glinr-code-removed',
  skipped: 'text-amber-700 dark:text-amber-400',
  noop: 'text-muted-foreground',
}

export function IacResultView({ results }: { results: IacItemResult[] }) {
  const { t } = useTranslation('settingsIac')
  const shown = results.filter(
    (r) => r.status !== 'noop' || hasIgnoredFields(r.warnings),
  )
  return (
    <ul className="space-y-1.5">
      {shown.map((r) => (
        <li key={changeKey(r) + r.action} className="font-mono text-sm">
          <span className={labelOf(statusStyle, r.status)}>
            {t(`iacPlan.status.${r.status}`, { defaultValue: r.status })}
          </span>{' '}
          <span className="text-foreground">{changeKey(r)}</span>
          {r.error ? (
            <span className="text-muted-foreground">: {r.error}</span>
          ) : null}
          {r.warnings?.map((w) => (
            <p key={w} className="text-xs text-amber-700 dark:text-amber-400">
              {t('iacPlan.warning', { message: w })}
            </p>
          ))}
        </li>
      ))}
    </ul>
  )
}
