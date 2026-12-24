// Drops control and bidi characters, so archive text cannot reorder or disguise what the plan shows.
export function archiveText(text: string): string {
  return text.replace(/[\p{Cc}\p{Cf}]/gu, '')
}

// ref: 4111880bbe6b
