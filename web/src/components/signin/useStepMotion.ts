import { useLayoutEffect, useRef } from 'react'

const STEP_MS = 200
const SHIFT_PX = 16
const FIELD =
  'input:not([type=hidden], [type=checkbox], [readonly], [tabindex="-1"])'

// Each signed-out route mounts its own shell, so the previous screen is remembered here.
let last: { rank: number; height: number } | null = null

/** useStepMotion slides and resizes the card when its `data-step` rank changes, and moves focus along. */
export function useStepMotion(enabled: boolean) {
  const box = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const outer = box.current
    const inner = content.current
    if (!outer || !inner) return
    const play = () => {
      // The deepest marked screen wins, for steps nested in a step.
      const step = Array.from(
        inner.querySelectorAll<HTMLElement>('[data-step]'),
      ).at(-1)
      if (!step) return
      const rank = Number(step.dataset.step)
      const height = inner.offsetHeight
      const from = last
      last = { rank, height }
      if (!from) return
      if (enabled && from.height !== height) {
        outer.animate?.(
          [{ height: `${from.height}px` }, { height: `${height}px` }],
          { duration: STEP_MS, easing: 'ease-out' },
        )
      }
      if (from.rank === rank) return
      if (!outer.contains(document.activeElement)) {
        step.querySelector<HTMLInputElement>(FIELD)?.focus({
          preventScroll: true,
        })
      }
      if (!enabled) return
      const forward = rank > from.rank
      const rtl = document.documentElement.dir === 'rtl'
      const shift = forward === rtl ? -SHIFT_PX : SHIFT_PX
      for (const part of step.querySelectorAll(
        ':scope > :not([data-anchor])',
      )) {
        part.animate?.(
          [
            { opacity: 0.1, translate: `${shift}px 0` },
            { opacity: 1, translate: '0 0' },
          ],
          { duration: STEP_MS, easing: 'ease-out' },
        )
      }
    }
    play()
    const mutations = new MutationObserver(play)
    mutations.observe(inner, {
      childList: true,
      subtree: true,
      attributeFilter: ['data-step'],
    })
    const sizes =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(play)
    sizes?.observe(inner)
    return () => {
      mutations.disconnect()
      sizes?.disconnect()
    }
  }, [enabled])
  return { box, content }
}

// ref: 4dcad636ab13
