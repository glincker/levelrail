import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Banner } from '@/components/ui/banner'
import type { ProjectImportPlan } from '../../queries/projectImport'
import { archiveText } from './archiveText'

// A hostile archive may list thousands of documents; the count still shows all of them.
const MAX_ROWS = 200

function Rows({ rows }: { rows: string[] }) {
  const t = useUntypedNamespaceT('projectImport')
  return (
    <ul className="space-y-1 text-sm break-words">
      {rows.slice(0, MAX_ROWS).map((row, i) => (
        <li key={`${String(i)}-${row}`}>{archiveText(row)}</li>
      ))}
      {rows.length > MAX_ROWS ? (
        <li className="text-muted-foreground">
          {t('plan.more', { n: rows.length - MAX_ROWS })}
        </li>
      ) : null}
    </ul>
  )
}

export function ImportSteps({ steps }: { steps: string[] }) {
  const t = useUntypedNamespaceT('projectImport')
  if (steps.length === 0) return null
  return (
    <section className="space-y-1.5">
      <h3 className="text-sm font-medium">{t('plan.manual')}</h3>
      <div className="text-muted-foreground">
        <Rows rows={steps} />
      </div>
    </section>
  )
}

export function ImportPlanView({ plan }: { plan: ProjectImportPlan }) {
  const t = useUntypedNamespaceT('projectImport')
  const warnings = plan.warnings ?? []
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground break-words">
        {t('plan.source', {
          project: archiveText(plan.source_project),
          version: archiveText(plan.source_version),
        })}
      </p>
      {plan.conflicts.length > 0 ? (
        <Banner
          variant="critical"
          title={t('plan.conflicts', { n: plan.conflicts.length })}
        >
          <Rows
            rows={plan.conflicts.map((c) => `${c.kind} ${c.name}: ${c.detail}`)}
          />
        </Banner>
      ) : null}
      {warnings.length > 0 ? (
        <Banner variant="warning" title={t('plan.warnings')}>
          <Rows rows={warnings} />
        </Banner>
      ) : null}
      <section className="space-y-1.5">
        <h3 className="text-sm font-medium">
          {t('plan.creates', { n: plan.creates.length })}
        </h3>
        <div className="max-h-56 overflow-y-auto rounded-lg bg-muted/40 px-3 py-2">
          <Rows rows={plan.creates.map((c) => `${c.kind} ${c.name}`)} />
        </div>
      </section>
      <ImportSteps steps={plan.manual_steps} />
    </div>
  )
}

// ref: 159ddefdbefb
