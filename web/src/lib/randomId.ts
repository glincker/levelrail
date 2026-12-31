/** 32 hex characters. crypto.randomUUID only exists on HTTPS or localhost, this works everywhere. */
export function randomId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

// ref: 342726e58f14
