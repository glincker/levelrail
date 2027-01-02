const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/ko',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 2288950997bc
