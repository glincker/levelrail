// The secret keys a diagnosis may ask for, each in the format its framework reads.
const FORMATS = {
  APP_KEY: (bytes) => `base64:${base64(bytes(32))}`,
  SECRET_KEY_BASE: (bytes) => hex(bytes(64)),
  SECRET_KEY: (bytes) => base64(bytes(48)),
} satisfies Record<string, (bytes: (n: number) => Uint8Array) => string>

export type AppKeyName = keyof typeof FORMATS

export function isAppKeyName(name: string): name is AppKeyName {
  return Object.hasOwn(FORMATS, name)
}

function base64(bytes: Uint8Array): string {
  return btoa(String.fromCharCode(...bytes))
}

function hex(bytes: Uint8Array): string {
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

export function generateAppKey(name: AppKeyName): string {
  return FORMATS[name]((n) => crypto.getRandomValues(new Uint8Array(n)))
}

// ref: d0328f3a7f1b
