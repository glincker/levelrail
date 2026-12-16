const DIGEST_CHARS = 12

// Digest when known, else the image reference, so a row is never blank.
export function shortDigest(digest?: string, image?: string): string {
  if (digest) {
    const hex = digest.includes(':') ? digest.split(':')[1] : digest
    return (hex ?? digest).slice(0, DIGEST_CHARS)
  }
  return image ?? ''
}

// ref: 0aa4b74bd30c
