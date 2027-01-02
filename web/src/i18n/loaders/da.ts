const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/da',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 7463b1f4fab4
