// The dry run as a diff: old value struck through, new value beside it.
import { useTranslation } from 'react-i18next'
import { parseChange } from './flowModel'

export function ChangeList({ changes }: { changes: string[] }) {
  const { t } = useTranslation('domainProxy')
  return (
    <div className="space-y-2">
      <h3 className="text-sm font-medium">{t('proxyPicker.changes.title')}</h3>
      {changes.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('proxyPicker.changes.none')}
        </p>
      ) : (
        <ul className="divide-y divide-border rounded-lg bg-card font-mono text-xs ring-1 ring-border">
          {changes.map((line) => {
            const change = parseChange(line)
            return (
              <li key={line} className="flex flex-wrap gap-x-2 p-2.5 break-all">
                {change.type === 'value' ? (
                  <>
                    <span className="font-medium">{change.field}</span>
                    <del className="text-destructive">{change.from || '-'}</del>
                    <span aria-hidden="true">&rarr;</span>
                    <ins className="text-tone-success no-underline">
                      {change.to || '-'}
                    </ins>
                  </>
                ) : (
                  <ins className="no-underline">{line}</ins>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

// ref: 119e9619c8c4
