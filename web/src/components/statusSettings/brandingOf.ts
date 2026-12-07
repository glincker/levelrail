import type { BrandingValues } from '../../lib/statusPageHelpers'
import type { StatusPageSettings } from '../../queries/statusPage'

export function brandingOf(s: StatusPageSettings): BrandingValues {
  return {
    accent: s.accent ?? '',
    logo_url: s.logo_url ?? '',
    about: s.about ?? '',
    website: s.website ?? '',
    noindex: s.noindex ?? false,
    powered_by: s.powered_by ?? true,
  }
}

// ref: 853df3835da2
