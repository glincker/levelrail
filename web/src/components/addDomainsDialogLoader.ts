// One shared loader so the idle preload and the lazy render hit the same chunk.
export const loadAddDomainsDialog = () =>
  import('./AddDomainsDialog').then((m) => ({ default: m.AddDomainsDialog }))

export function preloadAddDomainsDialog(): void {
  void loadAddDomainsDialog()
}

// ref: 96fe08db931f
