// Lazy per-file doc loading: the loader map lives in docsLoaders.ts and is
// imported only on the first doc load, keeping the help route's own chunk small.
export async function loadDocContent(relFile: string): Promise<string> {
  const { loadersByFile } = await import('./docsLoaders')
  const loader = loadersByFile.get(relFile)
  if (!loader) {
    throw new Error(`no bundled doc for ${relFile}`)
  }
  return loader()
}
