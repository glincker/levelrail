const VERSION_TAG = /^v?\d+([._-].*)?$/i

/** True when a redeploy should pull: a digest pinned image whose tag is not a version. */
export function redeployPulls(image: string): boolean {
  const [ref = '', digest] = image.split('@')
  if (!digest) return false
  const name = ref.slice(ref.lastIndexOf('/') + 1)
  const tag = name.split(':')[1]
  return tag === undefined || !VERSION_TAG.test(tag)
}
