import { useTranslation } from 'react-i18next'

export type T = (key: string, options?: Record<string, unknown>) => string

// The namespace stays out of the typed resources, like the other hub pages, to keep t() under the compiler depth limit.
export function useHubInventoryT(): T {
  return useTranslation('hubInventory').t
}

// Provider prices are reported in US dollars.
export const COST_CURRENCY = 'USD'

// ref: 54fbad14dcb6
