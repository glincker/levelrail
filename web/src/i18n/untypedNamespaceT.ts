import { useTranslation } from 'react-i18next'

export type UntypedT = (
  key: string,
  options?: Record<string, unknown>,
) => string

// Namespaces outside the typed resources map: one more entry there pushes every
// t() past the compiler depth limit, so the hook is re-typed to skip that generic.
const useUntypedTranslation = useTranslation as unknown as (ns: string) => {
  t: UntypedT
}

export function useUntypedNamespaceT(ns: string): UntypedT {
  return useUntypedTranslation(ns).t
}

// ref: aded1e3f0ff8
