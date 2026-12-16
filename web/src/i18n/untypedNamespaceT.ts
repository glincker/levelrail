import { useTranslation } from 'react-i18next'

export type UntypedT = (
  key: string,
  options?: Record<string, unknown>,
) => string

// Keys are plain strings now; this hook stays as a cheap string-typed t() for existing callers.
const useUntypedTranslation = useTranslation as unknown as (ns: string) => {
  t: UntypedT
}

export function useUntypedNamespaceT(ns: string): UntypedT {
  return useUntypedTranslation(ns).t
}

// ref: aded1e3f0ff8
