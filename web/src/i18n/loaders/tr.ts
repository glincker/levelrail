const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/tr',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: eb6d926b63ca
