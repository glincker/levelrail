const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/he',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: fd8fda1f08fb
