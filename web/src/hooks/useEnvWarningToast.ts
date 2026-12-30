import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { envWarningText } from '../lib/envWarningText'
import type { EnvWarning } from '../queries/appPreviewEnv'

/** Shows save warnings in a toast that stays until dismissed. */
export function useEnvWarningToast() {
  const { t } = useTranslation('envEditor')
  return useCallback(
    (warnings: EnvWarning[] | undefined) => {
      if (!warnings?.length) return
      toast.add({
        title: t('warning.title'),
        description: warnings
          .map((w) => `${w.key}: ${envWarningText(t, w)}`)
          .join(' '),
        type: 'warning',
        timeout: 0,
      })
    },
    [t],
  )
}

// ref: f25fa582e094
