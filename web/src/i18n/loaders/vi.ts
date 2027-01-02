const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/vi',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: cc31a002a510
