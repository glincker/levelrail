import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { usePipelineDefinitionGraph } from '../queries/pipelines'
import type { PipelineGraphNode } from '../types/pipelines'

// Read only: the YAML stays the source, so there is nothing to edit here.
export function PipelineDefinitionGraph({ yaml }: { yaml: string }) {
  const { t } = useTranslation('pipelines')
  const { mutate, data } = usePipelineDefinitionGraph()
  useEffect(() => {
    if (yaml.trim() !== '') {
      mutate(yaml)
    }
  }, [yaml, mutate])

  const columns = useMemo(() => {
    const out: PipelineGraphNode[][] = []
    for (const n of data?.nodes ?? []) {
      ;(out[n.depth] ??= []).push(n)
    }
    return out.filter(Boolean)
  }, [data])

  return (
    <section
      aria-label={t('definitionGraph.title')}
      className="space-y-2 rounded-lg border border-border p-3"
    >
      <div>
        <h3 className="text-sm font-semibold text-foreground">
          {t('definitionGraph.title')}
        </h3>
        <p className="text-xs text-muted-foreground">
          {t('definitionGraph.description')}
        </p>
      </div>
      {columns.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('definitionGraph.empty')}
        </p>
      ) : (
        <ol className="flex gap-4 overflow-x-auto pb-1">
          {columns.map((col, i) => (
            <li key={i} className="min-w-48 shrink-0 space-y-2">
              <ul className="space-y-2">
                {col.map((n) => (
                  <li
                    key={n.key}
                    className="rounded-md border border-border bg-card p-2 text-xs"
                  >
                    <p className="font-medium text-foreground">{n.name}</p>
                    {n.stage ? (
                      <p className="text-muted-foreground">
                        {t('definitionGraph.stage')}: {n.stage}
                      </p>
                    ) : null}
                    <p className="text-muted-foreground">
                      {n.needs.length > 0
                        ? `${t('definitionGraph.needs')}: ${n.needs.join(', ')}`
                        : t('definitionGraph.noDeps')}
                    </p>
                    <p className="mt-1 text-muted-foreground">
                      {t('definitionGraph.steps')}: {n.steps.length}
                    </p>
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

// ref: 4a3b7f637123
