const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/pl',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 4e49e54b7c31
