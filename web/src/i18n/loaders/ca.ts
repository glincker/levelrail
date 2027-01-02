const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/ca',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: af8c00469579
