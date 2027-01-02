const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/fi',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 1b86c6eb73ef
