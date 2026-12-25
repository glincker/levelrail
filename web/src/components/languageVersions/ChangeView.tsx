import { useTranslation } from 'react-i18next'
import type { LanguageChange } from '../../queries/languageVersions'

const LINE_TONE: Record<string, string> = {
  '+': 'bg-tone-success-soft text-tone-success',
  '-': 'bg-destructive/10 text-destructive',
}

// ChangeView shows the exact lines a pull request would write, or why none can be opened.
export function ChangeView({ change }: { change: LanguageChange }) {
  const { t } = useTranslation('languageVersions')
  return (
    <div className="min-w-0 space-y-2">
      {change.major ? (
        <p className="font-medium text-tone-warning">
          {t(`warning.${change.product}`)}
        </p>
      ) : null}
      {(change.files ?? []).map((file) => (
        <div key={file.path} className="min-w-0">
          <p className="break-all font-mono text-xs text-muted-foreground">
            {change.repo} {file.path}
          </p>
          <pre className="overflow-x-auto rounded-md border p-2 text-xs">
            {file.diff.map((line, i) => (
              <span
                key={`${line.op}${line.line}-${i}`}
                className={`block ${LINE_TONE[line.op] ?? ''}`}
              >
                {line.op} {line.text}
              </span>
            ))}
          </pre>
        </div>
      ))}
      {(change.kept ?? []).map((kept) => (
        <p
          key={`${kept.path}-${kept.reason}`}
          className="break-all text-xs text-muted-foreground"
        >
          {t(`kept.${kept.reason}`, { path: kept.path })}
        </p>
      ))}
      {change.reason ? (
        <>
          <p className="text-muted-foreground">
            {t(`reason.${change.reason}`)}
          </p>
          {(change.images ?? []).map((image) => (
            <p key={image.from} className="break-all font-mono text-xs">
              {image.from} → {image.to}
            </p>
          ))}
        </>
      ) : null}
    </div>
  )
}

// ref: 9fffd8355673
