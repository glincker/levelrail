import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  ExternalLinkGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { TONE } from '../kit/tone'
import { LEVEL_TONE } from '../nas/nasModel'
import type { Fix, Problem } from './homelabModel'
import { Card } from './parts'

function FixAction({
  fix,
  label,
  strong,
}: Readonly<{ fix: Fix; label: string; strong: boolean }>) {
  const className = cn(
    buttonVariants({ size: 'sm', variant: strong ? 'default' : 'outline' }),
    'shrink-0',
  )
  switch (fix.kind) {
    case 'nas':
      return (
        <Link
          to="/storage/nas"
          search={{ host: fix.host }}
          className={className}
        >
          {label}
        </Link>
      )
    case 'server':
      return (
        <Link to="/nodes/$id" params={{ id: fix.id }} className={className}>
          {label}
        </Link>
      )
    case 'backups':
      return (
        <Link to="/backups" className={className}>
          {label}
        </Link>
      )
    case 'backupTarget':
      return (
        <Link to="/settings/backup-targets" className={className}>
          {label}
        </Link>
      )
    case 'device':
      return (
        <a
          href={`http://${fix.ip}`}
          target="_blank"
          rel="noreferrer"
          className={className}
        >
          {label}
          <ExternalLinkGlassIcon className="size-3.5" aria-hidden="true" />
        </a>
      )
  }
}

export function AttentionList({ problems }: Readonly<{ problems: Problem[] }>) {
  const { t } = useTranslation('homelab')
  return (
    <Card label={t('attention')}>
      <h2 className="font-semibold">{t('attention')}</h2>
      {problems.length === 0 ? (
        <p className="text-muted-foreground">{t('nothing')}</p>
      ) : (
        <ul className="grid gap-2 xl:grid-cols-2">
          {problems.map((p) => {
            const tone = TONE[LEVEL_TONE[p.severity]]
            const Icon =
              p.severity === 'critical'
                ? CircleAlertGlassIcon
                : TriangleAlertGlassIcon
            return (
              <li
                key={p.id}
                className={cn(
                  'flex flex-wrap items-center gap-3 rounded-lg border p-3',
                  tone.soft,
                  tone.border,
                )}
              >
                <Icon
                  className={cn('size-5 shrink-0', tone.text)}
                  aria-hidden="true"
                />
                <div className="min-w-0 flex-1 basis-40">
                  <p className="font-medium break-words">
                    {t(`problem.${p.key}.title`, p.values)}
                  </p>
                  <p className="text-xs break-words text-muted-foreground">
                    <span className="sr-only">
                      {t(`level.${p.severity}`)}.{' '}
                    </span>
                    {p.subject ? `${p.subject} · ` : ''}
                    {t(`problem.${p.key}.hint`)}
                  </p>
                </div>
                <FixAction
                  fix={p.fix}
                  label={t(`problem.${p.key}.fix`)}
                  strong={p.severity === 'critical'}
                />
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

// ref: 0673190d8527
