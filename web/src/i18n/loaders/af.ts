const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/af',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 26b7ba9908b5
