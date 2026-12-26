// App pins live in the account's pinned pages, so they follow the person across browsers.
export const appPagePath = (name: string) => `/apps/${encodeURIComponent(name)}`

export const isAppPagePath = (path: string) => path.startsWith('/apps/')

/** Pinned entries first; the existing order holds inside each half. */
export function pinnedFirst<T>(
  items: readonly T[],
  isPinned: (item: T) => boolean,
): T[] {
  return [...items.filter(isPinned), ...items.filter((i) => !isPinned(i))]
}

// ref: e476a366f945
