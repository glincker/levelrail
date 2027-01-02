const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/el',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 8af44630492e
