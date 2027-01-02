const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/sr',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: e1e6b17df4b8
