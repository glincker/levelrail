import { useTranslation } from 'react-i18next'
import { InfoTip, StatusPill } from '@/components/kit'
import { FIT_VERDICT_TONE } from '../../lib/modelFit'
import type { FitReport, NodeFit } from '../../types/modelFit'

export function FitPill({ node }: { node: NodeFit }) {
  const { t } = useTranslation('models')
  return (
    <span className="inline-flex items-center gap-1">
      <StatusPill
        tone={FIT_VERDICT_TONE[node.verdict]}
        label={t(`fit.verdict.${node.verdict}`)}
        size="sm"
      />
      <InfoTip label={t('fit.how', { name: node.name })}>
        <div className="space-y-1.5 text-xs">
          <p className="font-mono">{node.arithmetic}</p>
          <p className="text-muted-foreground">
            {t(`fit.source.${node.weights_source}`)}
          </p>
          {node.context_assumed ? (
            <p className="text-muted-foreground">
              {t('fit.contextAssumed', { tokens: node.context_tokens })}
            </p>
          ) : null}
          {node.reserved_bytes > 0 ? (
            <p className="text-muted-foreground">{t('fit.reserved')}</p>
          ) : null}
          {node.reason ? <p>{node.reason}</p> : null}
          {node.suggestions.map((s) => (
            <p key={s}>{s}</p>
          ))}
        </div>
      </InfoTip>
    </span>
  )
}

// Node rows with a verdict each. `highlight` picks the row that matters
// (the node the form or the model is on).
export function FitNodeList({
  report,
  highlight,
}: {
  report: FitReport
  highlight: (n: NodeFit) => boolean
}) {
  const { t } = useTranslation('models')
  if (report.nodes.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('fit.noNodes')}</p>
  }
  return (
    <div className="space-y-1.5">
      <ul className="space-y-1">
        {report.nodes.map((n) => (
          <li
            key={n.node_id || 'local'}
            className="flex items-center justify-between gap-2 text-xs"
          >
            <span
              className={
                highlight(n)
                  ? 'font-medium text-foreground'
                  : 'text-muted-foreground'
              }
            >
              {n.name}
              {n.current ? ` (${t('fit.current')})` : ''}
              {n.eligible ? '' : ` (${t('fit.notSchedulable')})`}
            </span>
            <FitPill node={n} />
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">
        {t('fit.estimateOnly', { note: report.note })}
      </p>
    </div>
  )
}
