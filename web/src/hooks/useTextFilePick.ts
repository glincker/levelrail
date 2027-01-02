import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { readTextFile } from '../lib/readTextFile'

export interface PickedText {
  name: string
  text: string
}

/** Reads picked text files and keeps the messages for the ones that failed. */
export function useTextFilePick() {
  const { t } = useTranslation('common')
  const [error, setError] = useState<string | null>(null)

  // Keeps every readable file; one bad file does not lose the rest.
  async function readMany(
    files: readonly File[],
    maxBytes?: number,
  ): Promise<PickedText[]> {
    setError(null)
    const results = await Promise.all(
      files.map(async (file) => ({
        name: file.name,
        result: await readTextFile(file, maxBytes),
      })),
    )
    const picked: PickedText[] = []
    const failures: string[] = []
    for (const { name, result } of results) {
      if (result.ok) picked.push({ name, text: result.text })
      else failures.push(t(`fileRead.${result.reason}`, { name }))
    }
    if (failures.length > 0) setError(failures.join(' '))
    return picked
  }

  // Resolves null when there is nothing to use, so the field stays as it was.
  async function read(
    file: File | undefined,
    maxBytes?: number,
  ): Promise<string | null> {
    if (!file) return null
    const [picked] = await readMany([file], maxBytes)
    return picked?.text ?? null
  }

  return { read, readMany, error, setError }
}

// ref: fffbf1f29df6
