// Whole class names, because Tailwind only finds the ones written out.
const DELAYS = [
  '',
  '[animation-delay:60ms]',
  '[animation-delay:120ms]',
  '[animation-delay:180ms]',
  '[animation-delay:240ms]',
  '[animation-delay:300ms]',
  '[animation-delay:360ms]',
  '[animation-delay:420ms]',
] as const

/** rise lets the items of a list arrive one after the other; reduced motion shows them at once. */
export function rise(index: number): string {
  return `motion-safe:animate-[kit-enter_320ms_ease-out_both] ${DELAYS[Math.min(index, DELAYS.length - 1)] ?? ''}`
}

// ref: ad54276742a9
