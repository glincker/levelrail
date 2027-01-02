const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/ar',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: b4838b38207d
