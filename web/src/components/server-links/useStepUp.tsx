import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isStepUpRequired } from '../../queries/envProtection'
import { SERVER_LINKS_STEP_UP } from '../../queries/serverLinks'
import { StepUpDialog } from '../env/StepUpDialog'

// Runs an action again after the reader proves who they are.
export function useStepUp() {
  const { t } = useTranslation('serverLinks')
  const [retry, setRetry] = useState<(() => void) | null>(null)

  const onError = (again: () => void) => (error: unknown) => {
    if (isStepUpRequired(error)) setRetry(() => again)
  }

  const dialog = (
    <StepUpDialog
      scope={retry ? SERVER_LINKS_STEP_UP : null}
      description={t('stepUp')}
      onVerified={() => {
        setRetry(null)
        retry?.()
      }}
      onCancel={() => setRetry(null)}
    />
  )

  return { onError, dialog }
}

export const shownError = (error: Error | null) =>
  error && !isStepUpRequired(error) ? error.message : null

// ref: f118c3bed003
