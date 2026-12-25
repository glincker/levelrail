import type { BrandIconName } from './BrandIcon'

// Near-black marks vanish on dark surfaces, so they are lightened there.
export const DARK_MARK_CLASS: Partial<Record<BrandIconName, string>> = {
  docker: 'dark:brightness-0 dark:invert',
  github: 'dark:brightness-0 dark:invert',
  mysql: 'dark:brightness-0 dark:invert',
  django: 'dark:brightness-0 dark:invert',
  nextjs: 'dark:invert',
  rust: 'dark:invert',
}

// Marks the library draws in white: they vanish on a white tile and in the light theme.
export const WHITE_MARKS: ReadonlySet<BrandIconName> = new Set<BrandIconName>([
  'cursor',
  'dokploy',
  'ngrok',
  'planetscale',
  'resend',
  'windsurf',
])

// ref: 0c31e6efd474
