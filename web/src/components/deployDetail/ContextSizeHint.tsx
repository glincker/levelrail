import { LightbulbGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type { LogLine } from '../../hooks/useLogStream'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

// The two lines internal/contextsize writes into the build log.
const REPORT = /build context: ([\d.]+ [MG]B) in \d+ files(?:; largest: (.+))?/
const OVER = /build context is over ([\d.]+ [MG]B):/

/** Suggests a .dockerignore when the build log says the context is too large. */
export function ContextSizeHint({ lines }: { lines: LogLine[] }) {
  const t = useUntypedNamespaceT('buildContext')
  const limit = lines.map((l) => OVER.exec(l.line)).find(Boolean)?.[1]
  if (!limit) return null
  const report = lines.map((l) => REPORT.exec(l.line)).find(Boolean)
  return (
    <Alert>
      <LightbulbGlassIcon size="1.4em" />
      <AlertTitle>{t('title', { size: report?.[1] ?? '', limit })}</AlertTitle>
      <AlertDescription>
        {t('hint', { paths: report?.[2] ?? '' })}
      </AlertDescription>
    </Alert>
  )
}
