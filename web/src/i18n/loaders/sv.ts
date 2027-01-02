const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/sv',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 58613eb19abc
