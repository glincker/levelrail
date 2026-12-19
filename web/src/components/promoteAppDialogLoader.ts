// One shared loader so the idle preload and the lazy render hit the same chunk.
export const loadPromoteAppDialog = () =>
  import('./PromoteAppDialog').then((m) => ({ default: m.PromoteAppDialog }))

export function preloadPromoteAppDialog(): void {
  void loadPromoteAppDialog()
}

// ref: 2ab42d8a3c1a
