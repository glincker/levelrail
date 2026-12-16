import { useUntypedNamespaceT, type UntypedT } from '@/i18n/untypedNamespaceT'

export type T = UntypedT

// The namespace stays out of the typed resources, like the other hub pages, to keep t() under the compiler depth limit.
export function useHubInventoryT(): T {
  return useUntypedNamespaceT('hubInventory')
}

// Provider prices are reported in US dollars.
export const COST_CURRENCY = 'USD'

// ref: 54fbad14dcb6
