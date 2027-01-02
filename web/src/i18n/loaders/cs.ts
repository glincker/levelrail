const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/cs',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 87c34c4a0970
