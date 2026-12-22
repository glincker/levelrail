import { useTranslation } from 'react-i18next'
import { ApiError } from '../../lib/apiError'
import { useRequiredChecks } from './useRequiredChecks'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Names to mark as required in branch protection so a pull request waits for the pipeline.
export function RequiredChecksList({ appName }: { appName: string }) {
  const { t } = useTranslation('ciChecks')
  const q = useRequiredChecks(appName)

  // The pipeline engine is optional; without it there is nothing to show.
  if (q.isError && q.error instanceof ApiError && q.error.status >= 501) {
    return null
  }

  return (
    <div className="space-y-2">
      <p className="text-sm font-medium">{t('title')}</p>
      {q.isPending ? (
        <p className="text-xs text-muted-foreground">{t('loading')}</p>
      ) : q.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {q.error.message}
        </p>
      ) : q.data.checks.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('empty')}</p>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">{t('hint')}</p>
          <ul className="flex flex-wrap gap-1.5">
            {q.data.checks.map((c) => (
              <li
                key={c.name}
                className="max-w-full truncate rounded-md border px-2 py-0.5 font-mono text-xs"
              >
                <ClipReveal text={c.name} />
                {c.name}
              </li>
            ))}
          </ul>
        </>
      )}
      {q.data?.warnings.map((w) => (
        <p key={w} role="status" className="text-xs text-muted-foreground">
          {w}
        </p>
      ))}
    </div>
  )
}

// ref: a2bfc2ed86fe
