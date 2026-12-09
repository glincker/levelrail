import { useTranslation } from 'react-i18next'
import type { CapturedMessage } from '../../types/requestCapture'
import { visibleText } from '../../lib/visibleText'

/** Masked headers and body of captured traffic, rendered as text only. */
export function CapturedMessageView({
  message,
  truncated,
}: {
  message: CapturedMessage
  truncated: boolean
}) {
  const { t } = useTranslation('requestInspector')
  const headers = Object.entries(message.headers).sort(([a], [b]) =>
    a.localeCompare(b),
  )
  return (
    <div className="space-y-3">
      <section aria-label={t('detail.headers')} className="space-y-1">
        <h4 className="text-xs font-medium text-muted-foreground">
          {t('detail.headers')}
        </h4>
        <dl className="divide-y rounded-md border text-xs">
          {headers.map(([name, values]) => (
            <div key={name} className="flex flex-wrap gap-x-3 px-2 py-1">
              <dt className="w-36 shrink-0 break-all font-medium">
                {visibleText(name)}
              </dt>
              <dd className="min-w-0 flex-1 basis-40 break-all font-mono">
                {visibleText(values.join(', '))}
              </dd>
            </div>
          ))}
        </dl>
      </section>
      <section aria-label={t('detail.body')} className="space-y-1">
        <h4 className="text-xs font-medium text-muted-foreground">
          {t('detail.body')}
          {truncated ? ` (${t('detail.truncated')})` : ''}
        </h4>
        {message.body_note ? (
          <p className="text-xs text-muted-foreground">
            {visibleText(message.body_note)}
          </p>
        ) : null}
        {message.body ? (
          <pre
            tabIndex={0}
            className="max-h-64 overflow-auto rounded-md border bg-muted/40 p-2 text-xs whitespace-pre-wrap break-all"
          >
            {visibleText(message.body)}
          </pre>
        ) : message.body_note ? null : (
          <p className="text-xs text-muted-foreground">{t('detail.noBody')}</p>
        )}
      </section>
    </div>
  )
}

// ref: 48e584b786a3
