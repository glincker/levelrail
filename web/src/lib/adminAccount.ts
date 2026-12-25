import { passwordRequirements, scorePassword } from './passwordStrength'

/** The CLI's setup admin command defaults to the first one. */
export const SUGGESTED_USERNAMES = ['admin', 'owner', 'ops'] as const

// Mirrors internal/identity MaxEmailBytes; the server's check still wins.
export const MAX_USERNAME_BYTES = 254

export type UsernameProblem = 'characters' | 'long'

/** usernameProblem previews the server's username rules while someone types. Empty is not a problem yet. */
export function usernameProblem(value: string): UsernameProblem | null {
  const name = value.trim()
  if (/[\s\p{Cc}\p{Cf}\p{Cs}\p{Co}]/u.test(name)) return 'characters'
  if (new TextEncoder().encode(name).length > MAX_USERNAME_BYTES) return 'long'
  return null
}

// No look-alikes (0 O 1 l I), so it survives being read off a screen.
const ALPHABET =
  'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789-_.!@#%+='
const GENERATED_LENGTH = 20

function randomPassword(): string {
  // Bytes past the last full multiple are dropped, or some characters would come up more often.
  const limit = 256 - (256 % ALPHABET.length)
  let out = ''
  while (out.length < GENERATED_LENGTH) {
    for (const b of crypto.getRandomValues(new Uint8Array(GENERATED_LENGTH))) {
      if (b < limit && out.length < GENERATED_LENGTH) {
        out += ALPHABET.charAt(b % ALPHABET.length)
      }
    }
  }
  return out
}

/** generatePassword returns a random password that passes every character class and the top strength score. */
export function generatePassword(): string {
  for (;;) {
    const pw = randomPassword()
    if (
      Object.values(passwordRequirements(pw)).every(Boolean) &&
      scorePassword(pw) === 4
    ) {
      return pw
    }
  }
}

// ref: 8c2d65e11bac
