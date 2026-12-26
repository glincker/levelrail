import { useTranslation } from 'react-i18next'

type FeedbackT = (key: string, options?: Record<string, unknown>) => string

// Untyped because the typed resources already sit at the compiler depth limit.
export function useActionFeedbackT(): FeedbackT {
  const { t } = useTranslation('actionFeedback' as never)
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion
  return t as unknown as FeedbackT
}

// ref: d223e6bd4679
