const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/it',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 44e35f5427aa
