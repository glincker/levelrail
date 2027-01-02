const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/uk',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))

// ref: 8cba01b213d2
