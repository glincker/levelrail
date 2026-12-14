import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { DOT_CLASS, statusTone } from './workersModel'

// Dot plus word, so the state never rests on colour alone.
export function DeployStatus({ status }: Readonly<{ status?: string }>) {
  const { t } = useTranslation('cloudflareHub')
  if (!status) return null
  return (
    <span className="inline-flex items-center gap-1.5 text-xs">
      <span
        aria-hidden="true"
        className={cn('size-1.5 rounded-full', DOT_CLASS[statusTone(status)])}
      />
      {t(`workers.status.${status}`, { defaultValue: status })}
    </span>
  )
}

// ref: 6da982ef0f0e
