import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { FIX_TONE } from '../dashboard/fixTone'
import type { Fix, Problem } from './homelabModel'

/** Squared controls: device panels carry hard edges, so pills look foreign on them. */
export const SQUARE = 'look-glass:rounded-(--glinr-radius-control)'

// eslint-disable-next-line react-refresh/only-export-components
export function fixClass(severity: Problem['severity']) {
  return cn(
    buttonVariants({ size: 'sm', variant: 'outline' }),
    FIX_TONE[severity === 'critical' ? 'danger' : 'warning'],
    SQUARE,
    'shrink-0',
  )
}

function FixLink({
  fix,
  className,
  label,
  name,
}: Readonly<{ fix: Fix; className: string; label: string; name: string }>) {
  const props = { className, 'aria-label': name }
  switch (fix.kind) {
    case 'nas':
      return (
        <Link to="/storage/nas" search={{ host: fix.host }} {...props}>
          {label}
        </Link>
      )
    case 'server':
      return (
        <Link to="/nodes/$id" params={{ id: fix.id }} {...props}>
          {label}
        </Link>
      )
    case 'backupTarget':
      return (
        <Link to="/settings/backup-targets" {...props}>
          {label}
        </Link>
      )
    case 'device':
      return (
        <a
          href={`http://${fix.ip}`}
          target="_blank"
          rel="noreferrer noopener"
          {...props}
        >
          {label}
          <ExternalLinkGlassIcon className="size-3.5" aria-hidden="true" />
        </a>
      )
  }
}

/** Each problem of one device with its single fix. `action` swaps the fix where the page can do better than a link. */
export function ProblemLines({
  problems,
  action,
  className,
}: Readonly<{
  problems: Problem[]
  className?: string
  action?: (problem: Problem) => ReactNode
}>) {
  const { t } = useTranslation(['homelab', 'nas'])
  if (problems.length === 0) return null
  return (
    <ul
      className={cn('divide-y divide-border border-t border-border', className)}
    >
      {problems.map((p) => {
        // Status codes from the device never reach the page as is.
        const title = t(`homelab:problem.${p.key}.title`, {
          ...p.values,
          status: t(`nas:state.${String(p.values?.status)}`, {
            defaultValue: t('nas:state.unknown'),
          }),
        })
        const label = t(`homelab:problem.${p.key}.fix`)
        return (
          <li
            key={p.id}
            className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2 last:pb-0"
          >
            <div className="min-w-0 flex-1 basis-40">
              <p
                className={cn(
                  'text-sm font-medium wrap-anywhere',
                  p.severity === 'critical'
                    ? 'text-tone-danger'
                    : 'text-tone-warning',
                )}
              >
                <span className="sr-only">
                  {t(`homelab:level.${p.severity}`)}:{' '}
                </span>
                {title}
              </p>
              <p className="text-xs text-pretty text-muted-foreground">
                {t(`homelab:problem.${p.key}.hint`)}
              </p>
            </div>
            {action?.(p) ?? (
              <FixLink
                fix={p.fix}
                className={fixClass(p.severity)}
                label={label}
                name={`${label}: ${p.subject}, ${title}`}
              />
            )}
          </li>
        )
      })}
    </ul>
  )
}

// ref: adf822d2f470
