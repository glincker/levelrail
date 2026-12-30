import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { ErrorException, ErrorFrame } from '../../types/errorTracking'

function location(f: {
  filename?: string
  module?: string
  abs_path?: string
  lineno?: number
  colno?: number
}): string {
  let at = f.filename ?? f.module ?? f.abs_path ?? '?'
  if (f.lineno) {
    at += `:${String(f.lineno)}`
    if (f.colno) at += `:${String(f.colno)}`
  }
  return at
}

type FrameLink = (frame: ErrorFrame) => string | null

function FrameRow({ frame, href }: { frame: ErrorFrame; href: string | null }) {
  const { t } = useTranslation('errors')
  return (
    <li className={frame.in_app ? 'break-all text-foreground' : 'break-all'}>
      {frame.function ?? '?'} (
      {href ? (
        <a
          href={href}
          target="_blank"
          rel="noreferrer noopener"
          className="underline underline-offset-2 hover:text-foreground"
        >
          {location(frame)}
        </a>
      ) : (
        location(frame)
      )}
      )
      {frame.source_mapped ? (
        <Badge
          variant="outline"
          className="ml-1.5 align-middle"
          title={
            frame.generated
              ? t('detail.mappedFrom', {
                  position: location(frame.generated),
                })
              : undefined
          }
        >
          {t('detail.mapped')}
        </Badge>
      ) : null}
    </li>
  )
}

/** StackTrace lists each exception's frames, innermost first. */
export function StackTrace({
  exceptions,
  frameLink,
}: {
  exceptions: ErrorException[]
  frameLink?: FrameLink
}) {
  const { t } = useTranslation('errors')
  if (exceptions.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{t('detail.noStack')}</p>
    )
  }
  return exceptions.map((ex, i) => (
    <div
      key={`${ex.type ?? 'exception'}-${String(i)}`}
      className="space-y-1 rounded-md bg-muted px-3 py-2"
    >
      <p className="font-mono text-xs font-medium text-foreground">
        {ex.type}
        {ex.value ? `: ${ex.value}` : ''}
      </p>
      <ol className="space-y-0.5 font-mono text-xs text-muted-foreground">
        {[...ex.frames].reverse().map((f, n) => (
          <FrameRow
            key={`${f.filename ?? f.module ?? ''}-${f.function ?? ''}-${String(n)}`}
            frame={f}
            href={frameLink?.(f) ?? null}
          />
        ))}
      </ol>
    </div>
  ))
}

// ref: 73acc9b614fb
