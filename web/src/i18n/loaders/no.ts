const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/no',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 158a5c7c5384
