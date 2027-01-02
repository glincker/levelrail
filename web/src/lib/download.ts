// The one way to hand the browser a file. The object URL is always revoked,
// and the content is never logged or kept (it may be a key or recovery codes).

/** Set revokeAfterMs when revoking at once would cancel a large download. */
export function downloadBlob(
  filename: string,
  blob: Blob,
  revokeAfterMs?: number,
): void {
  const url = URL.createObjectURL(blob)
  try {
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    // Not attached to the page, so an open dialog sees no outside click.
    a.click()
  } finally {
    if (revokeAfterMs === undefined) URL.revokeObjectURL(url)
    else setTimeout(() => URL.revokeObjectURL(url), revokeAfterMs)
  }
}

export function downloadContent(
  filename: string,
  content: string,
  type = 'text/plain',
): void {
  downloadBlob(filename, new Blob([content], { type }))
}

// ref: 378c15deb23f
