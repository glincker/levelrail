const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/hu',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 394414c35514
