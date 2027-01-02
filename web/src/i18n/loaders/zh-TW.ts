const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/zh-TW',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 294715bade67
