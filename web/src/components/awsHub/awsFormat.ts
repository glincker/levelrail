import { useTranslation } from 'react-i18next'

export type T = (key: string, options?: Record<string, unknown>) => string

// The namespace stays out of the typed resources: one more entry pushes the
// shared t() past the compiler depth limit, so this hub reads by plain string keys.
export function useAwsT(): T {
  return useTranslation('awsHub' as never).t
}

// ref: 8c2831e618fe
