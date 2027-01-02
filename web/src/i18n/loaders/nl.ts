const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/nl',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 899865f80fd6
