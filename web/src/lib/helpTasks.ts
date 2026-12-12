import type { DocCategory } from '../types/docs'

export interface HelpTaskGroup {
  name: string
  docs: DocCategory['docs']
}

/** One group per task subheading, falling back to the category itself. */
export function groupByTask(categories: DocCategory[]): HelpTaskGroup[] {
  const groups = new Map<string, HelpTaskGroup['docs']>()
  for (const category of categories) {
    for (const doc of category.docs) {
      const name = doc.task ?? category.name
      groups.set(name, [...(groups.get(name) ?? []), doc])
    }
  }
  return [...groups].map(([name, docs]) => ({ name, docs }))
}

// ref: 6cdb95539468
