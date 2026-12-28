import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { HOST_ACTIONS_STEP_UP } from '../../queries/hostActions'

const StepUpDialog = lazy(() =>
  import('../env/StepUpDialog').then((m) => ({ default: m.StepUpDialog })),
)

// The password prompt for useHostStepUp, loaded only when it is needed.
export function HostStepUpDialog({
  waiting,
}: {
  waiting: { verified: () => void; cancel: () => void } | null
}) {
  const { t } = useTranslation('hostActions')
  if (!waiting) return null
  return (
    <Suspense fallback={null}>
      <StepUpDialog
        scope={HOST_ACTIONS_STEP_UP}
        description={t('stepUp')}
        onVerified={waiting.verified}
        onCancel={waiting.cancel}
      />
    </Suspense>
  )
}

// ref: f5dcc610bfc0
