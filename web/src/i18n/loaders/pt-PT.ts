const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/pt-PT',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 0f2ebdde9050
