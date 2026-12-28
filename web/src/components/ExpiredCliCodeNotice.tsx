import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { deviceAuthRequestsQueryOptions } from '../queries/deviceAuth'
import type { DeviceAuthRequest } from '../queries/deviceAuth'

/** ExpiredCliCodeNotice explains a login link whose code is no longer pending. */
export function ExpiredCliCodeNotice({ code }: { code: string }) {
  const { t } = useTranslation('attention')
  const { data, dataUpdatedAt, isFetchedAfterMount } = useQuery(
    deviceAuthRequestsQueryOptions(),
  )
  const match = data?.find((r) => r.user_code === code)
  const [seen, setSeen] = useState<DeviceAuthRequest | null>(null)
  if (match && seen?.user_code !== match.user_code) setSeen(match)
  if (match || !isFetchedAfterMount) return null
  // A code that left the list before its expiry was decided here, not lost.
  if (seen?.user_code === code && Date.parse(seen.expires_at) > dataUpdatedAt) {
    return null
  }
  return (
    <Alert role="alert" className="mb-3">
      <TriangleAlertGlassIcon
        className="size-6 text-tone-warning"
        aria-hidden="true"
      />
      <AlertDescription>{t('deviceLogin.linkGone', { code })}</AlertDescription>
    </Alert>
  )
}

// ref: d77017428361
