import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { ComposeStackService } from '../types/compose'

/** Names the protected services of a stack before a deploy or rollback is refused for them. */
export function ComposeLockNotice({
  services,
}: {
  services: ComposeStackService[]
}) {
  const { t } = useTranslation('compose')
  const locked = services.filter((s) => s.protected)
  if (locked.length === 0) return null
  return (
    <Alert variant="warning">
      <LockGlassIcon size="1.7em" aria-hidden="true" />
      <AlertDescription>
        <p>{t('locked.notice')}</p>
        <ul className="mt-1 grid gap-0.5">
          {locked.map((s) => (
            <li key={s.name} className="break-words">
              {t('locked.item', {
                service: s.name,
                reason: s.protected_reason ?? '',
              })}
              <span className="block text-xs text-muted-foreground">
                {t('locked.unlock', { service: s.name })}
              </span>
            </li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}

// ref: 17e7493487c3
