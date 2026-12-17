// Collects files from a dropped folder or a multi file pick, recursively and in memory.
const MAX_DEPTH = 8
const SKIP = /^\./

async function entryFiles(
  entry: FileSystemEntry,
  depth: number,
): Promise<File[]> {
  if (SKIP.test(entry.name) || depth > MAX_DEPTH) return []
  if (entry.isFile) {
    return [
      await new Promise<File>((ok, fail) => {
        ;(entry as FileSystemFileEntry).file(ok, fail)
      }),
    ]
  }
  const reader = (entry as FileSystemDirectoryEntry).createReader()
  const out: File[] = []
  // readEntries returns batches, so keep asking until it is empty.
  for (;;) {
    const batch = await new Promise<FileSystemEntry[]>((ok, fail) => {
      reader.readEntries(ok, fail)
    })
    if (batch.length === 0) break
    for (const e of batch) out.push(...(await entryFiles(e, depth + 1)))
  }
  return out
}

export async function filesFromDrop(dt: DataTransfer): Promise<File[]> {
  const entries = Array.from(dt.items)
    .map((i) =>
      typeof i.webkitGetAsEntry === 'function' ? i.webkitGetAsEntry() : null,
    )
    .filter((e): e is FileSystemEntry => e !== null)
  if (entries.length === 0) return Array.from(dt.files)
  const nested = await Promise.all(entries.map((e) => entryFiles(e, 0)))
  return nested.flat()
}

// ref: a33a9733d072
