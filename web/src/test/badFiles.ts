import { vi } from 'vitest'

/** A picked file over any read limit. */
export function oversizedFile(name: string): File {
  const file = new File(['x'], name)
  Object.defineProperty(file, 'size', { value: 2 ** 30 })
  return file
}

/** A picked file whose read rejects. */
export function unreadableFile(name: string): File {
  const file = new File(['x'], name)
  vi.spyOn(file, 'arrayBuffer').mockRejectedValue(new Error('read failed'))
  vi.spyOn(file, 'text').mockRejectedValue(new Error('read failed'))
  return file
}

// ref: 22a6a8105a85
