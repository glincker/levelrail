import { useUntypedNamespaceT, type UntypedT } from '@/i18n/untypedNamespaceT'

export type T = UntypedT

// The namespace stays out of the typed resources: one more entry pushes the
// shared t() past the compiler depth limit, so this hub reads by plain string keys.
export function useAwsT(): T {
  return useUntypedNamespaceT('awsHub')
}

// ref: 8c2831e618fe
