import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { copyText } from '@/lib/clipboard'
import type {
  SchemaDiff,
  SchemaDiffChange,
} from '../../../queries/databaseBranches'

const KIND_STYLE: Record<SchemaDiffChange['kind'], string> = {
  added: 'text-tone-success',
  removed: 'text-tone-danger',
  changed: 'text-tone-warning',
}
const KIND_MARK: Record<SchemaDiffChange['kind'], string> = {
  added: '+',
  removed: '-',
  changed: '~',
}
const KINDS = ['added', 'removed', 'changed'] as const

function changeLabel(c: SchemaDiffChange): string {
  if (c.object === 'schema') return c.name
  return [c.schema, c.table, c.name].filter(Boolean).join('.')
}

export type SchemaDiffBody = Pick<
  SchemaDiff,
  'summary' | 'changes' | 'sql' | 'truncated'
>

/** SchemaDiffResult lists the changes of one schema diff and copies its SQL. */
export function SchemaDiffResult({
  result,
}: Readonly<{ result: SchemaDiffBody }>) {
  const { t } = useTranslation('dbBranches')

  function copySql() {
    void copyText(result.sql, undefined, { title: t('schemaDiff.copied') })
  }

  return (
    <>
      <ul className="flex flex-wrap gap-4 text-sm">
        {KINDS.map((k) => (
          <li key={k} className={KIND_STYLE[k]}>
            {t(`schemaDiff.${k}`, { count: result.summary[k] })}
          </li>
        ))}
      </ul>
      {result.truncated ? (
        <Alert>
          <AlertDescription>{t('schemaDiff.truncated')}</AlertDescription>
        </Alert>
      ) : null}
      {result.changes.length === 0 ? (
        <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
          {t('schemaDiff.none')}
        </p>
      ) : (
        <div className="space-y-3">
          {KINDS.map((k) => {
            const rows = result.changes.filter((c) => c.kind === k)
            return rows.length === 0 ? null : (
              <section key={k} aria-label={t(`schemaDiff.group.${k}`)}>
                <h3 className="mb-1 text-xs font-medium text-muted-foreground uppercase">
                  {t(`schemaDiff.group.${k}`)}
                </h3>
                <ul className="divide-y rounded-lg border font-mono text-xs">
                  {rows.map((c) => (
                    <li
                      key={`${c.object}:${changeLabel(c)}`}
                      className={`flex flex-wrap gap-x-2 px-3 py-1.5 ${KIND_STYLE[k]}`}
                    >
                      <span aria-hidden="true">{KIND_MARK[k]}</span>
                      <span className="text-muted-foreground">
                        {t(`schemaDiff.object.${c.object}`)}
                      </span>
                      <span className="break-all">{changeLabel(c)}</span>
                      {c.data_loss ? (
                        <Badge
                          variant="outline"
                          className="px-1.5 py-0 font-sans text-tone-danger"
                        >
                          {t('schemaDiff.dataLoss')}
                        </Badge>
                      ) : null}
                      {c.before && c.after ? (
                        <span className="w-full break-all text-muted-foreground">
                          {c.before} {'->'} {c.after}
                        </span>
                      ) : null}
                    </li>
                  ))}
                </ul>
              </section>
            )
          })}
        </div>
      )}
      {result.sql ? (
        <div className="space-y-2">
          <p className="text-xs text-muted-foreground">
            {t('schemaDiff.review')}
          </p>
          <Button variant="outline" size="sm" onClick={copySql}>
            {t('schemaDiff.copySql')}
          </Button>
        </div>
      ) : null}
    </>
  )
}
