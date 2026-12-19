// One shared loader so the idle preload and the lazy render hit the same chunk.
export const loadDeploySheet = () =>
  import('./DeploySheet').then((m) => ({ default: m.DeploySheet }))

export function preloadDeploySheet(): void {
  void loadDeploySheet()
}

// ref: 941bac0f4539
