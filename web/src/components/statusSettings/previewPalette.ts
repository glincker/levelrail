// Classes over the public page variables, independent of the dashboard theme.
export const PREVIEW = {
  page: 'border-[var(--sp-line)] bg-[var(--sp-bg)] text-[var(--sp-fg)]',
  card: 'border-[var(--sp-line)] bg-[var(--sp-card)]',
  muted: 'text-[var(--sp-muted)]',
  accent: 'fill-[var(--sp-maint)]',
  edge: {
    operational: 'border-l-[var(--sp-ok)]',
    degraded: 'border-l-[var(--sp-warn)]',
    outage: 'border-l-[var(--sp-bad)]',
    maintenance: 'border-l-[var(--sp-maint)]',
    unknown: 'border-l-[var(--sp-none)]',
  } as Record<string, string>,
  fill: {
    operational: 'fill-[var(--sp-ok)]',
    degraded: 'fill-[var(--sp-warn)]',
    outage: 'fill-[var(--sp-bad)]',
    none: 'fill-[var(--sp-none)]',
  } as Record<string, string>,
}

// ref: 440b2c103e9c
