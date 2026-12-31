import { useTranslation } from 'react-i18next'

export type PasteT = (key: string, options?: Record<string, unknown>) => string

/** usePasteT reads the paste.* strings without suspending the dialog while the namespace loads. */
export function usePasteT(): PasteT {
  const { t } = useTranslation('formChecks', { useSuspense: false })
  const untyped = t as unknown as PasteT
  return (key, options) => untyped(`paste.${key}`, options)
}

// ref: 4ac70060c850
