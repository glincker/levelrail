// One module per language keeps its file map out of the first-load chunk.
// `base` keeps the map keys short, which keeps this chunk in budget.
const files = import.meta.glob<{ default: object }>('./*.json', {
  base: '../../locales/zh-CN',
})

export const load = (namespace: string) =>
  files[`./${namespace}.json`]?.() ??
  Promise.reject(new Error(`unknown namespace ${namespace}`))
