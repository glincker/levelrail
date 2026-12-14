// Raw-markdown loader map for every bundled doc. Kept out of docsContent.ts
// so the map (one entry per doc) is fetched only when a doc is first opened,
// not with the docsContent module that the help route imports up front.
const rawLoaders = import.meta.glob(
  ['../../../docs/**/*.md', '!../../../docs/how-to/**'],
  {
    query: '?raw',
    import: 'default',
  },
) as Record<string, () => Promise<string>>

// Keys come back relative to this file ("../../../docs/getting-started.md");
// normalized to the same doc-relative path used everywhere else.
export const loadersByFile = new Map<string, () => Promise<string>>()
for (const [key, loader] of Object.entries(rawLoaders)) {
  const relFile = key.replace('../../../docs/', '')
  loadersByFile.set(relFile, loader)
}

// ref: ba45c96490ff
