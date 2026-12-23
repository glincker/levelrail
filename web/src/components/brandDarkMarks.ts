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

// ref: 0c31e6efd474
