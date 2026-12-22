import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Popover as PopoverPrimitive } from '@base-ui/react/popover'
import { Tooltip as TooltipPrimitive } from '@base-ui/react/tooltip'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'

const FOCUSABLE = 'a[href],button,[role="button"],[tabindex]'
const LONG_PRESS_MS = Number(import.meta.env.VITE_CLIP_LONG_PRESS_MS ?? 500)

type Mode = 'none' | 'tip' | 'pop'

function focusVisible(el: HTMLElement): boolean {
  try {
    return el.matches(':focus-visible')
  } catch {
    return true
  }
}

// Sits as the first child of a clipped button or link and reveals the full
// text from the interactive parent itself (hover, keyboard focus, long press),
// so no interactive element is nested. Replaces the hover-only title attribute.
export function ClipReveal({ text }: { text?: string }) {
  const { t } = useTranslation('common')
  const marker = useRef<HTMLSpanElement>(null)
  const [host, setHost] = useState<HTMLElement | null>(null)
  const [mode, setMode] = useState<Mode>('none')
  const id = useId()
  const { copied, copy } = useCopyToClipboard()

  useLayoutEffect(() => {
    setHost(marker.current?.parentElement ?? null)
  }, [])

  // The nearest focusable ancestor keeps focus; a lone clipped span gets a tab stop.
  const target = host ? (host.closest<HTMLElement>(FOCUSABLE) ?? host) : null

  useEffect(() => {
    if (!host || !target || target !== host || !text) return
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => {
      if (host.scrollWidth > host.clientWidth) host.tabIndex = 0
      else host.removeAttribute('tabindex')
    })
    ro.observe(host)
    return () => {
      ro.disconnect()
    }
  }, [host, target, text])

  useEffect(() => {
    if (!host || !target || !text) return
    const clipped = () => host.scrollWidth > host.clientWidth
    let timer: ReturnType<typeof setTimeout> | undefined
    let swallowClick = false
    const clear = () => {
      clearTimeout(timer)
    }
    const showTip = () => {
      if (clipped()) setMode((m) => (m === 'pop' ? m : 'tip'))
    }
    const hideTip = () => {
      setMode((m) => (m === 'tip' ? 'none' : m))
    }
    const onFocusIn = () => {
      if (focusVisible(target)) showTip()
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMode('none')
    }
    const onDown = (e: PointerEvent) => {
      if (e.pointerType !== 'touch' || !clipped()) return
      clear()
      timer = setTimeout(() => {
        swallowClick = true
        setMode('pop')
      }, LONG_PRESS_MS)
    }
    const onClickCapture = (e: Event) => {
      if (!swallowClick) return
      swallowClick = false
      e.preventDefault()
      e.stopPropagation()
    }
    host.addEventListener('mouseenter', showTip)
    host.addEventListener('mouseleave', hideTip)
    target.addEventListener('focusin', onFocusIn)
    target.addEventListener('focusout', hideTip)
    target.addEventListener('keydown', onKey)
    target.addEventListener('pointerdown', onDown)
    target.addEventListener('pointerup', clear)
    target.addEventListener('pointercancel', clear)
    target.addEventListener('pointerleave', clear)
    target.addEventListener('click', onClickCapture, true)
    return () => {
      clear()
      host.removeEventListener('mouseenter', showTip)
      host.removeEventListener('mouseleave', hideTip)
      target.removeEventListener('focusin', onFocusIn)
      target.removeEventListener('focusout', hideTip)
      target.removeEventListener('keydown', onKey)
      target.removeEventListener('pointerdown', onDown)
      target.removeEventListener('pointerup', clear)
      target.removeEventListener('pointercancel', clear)
      target.removeEventListener('pointerleave', clear)
      target.removeEventListener('click', onClickCapture, true)
    }
  }, [host, target, text])

  useEffect(() => {
    if (!host || !target || mode !== 'tip') return
    target.setAttribute('aria-describedby', id)
    return () => {
      target.removeAttribute('aria-describedby')
    }
  }, [host, target, mode, id])

  return (
    <>
      <span ref={marker} hidden />
      {host && text && mode === 'tip' ? (
        <TooltipPrimitive.Root open>
          <TooltipPrimitive.Portal>
            <TooltipPrimitive.Positioner
              anchor={host}
              side="top"
              sideOffset={4}
              className="isolate z-50"
            >
              <TooltipPrimitive.Popup
                id={id}
                role="tooltip"
                className="w-fit max-w-xs rounded-md bg-foreground px-3 py-1.5 text-xs break-all text-background"
              >
                {text}
              </TooltipPrimitive.Popup>
            </TooltipPrimitive.Positioner>
          </TooltipPrimitive.Portal>
        </TooltipPrimitive.Root>
      ) : null}
      {host && text && mode === 'pop' ? (
        <PopoverPrimitive.Root
          open
          onOpenChange={(open) => {
            if (!open) setMode('none')
          }}
        >
          <PopoverPrimitive.Portal>
            <PopoverPrimitive.Positioner
              anchor={host}
              side="bottom"
              sideOffset={4}
              className="isolate z-50"
            >
              <PopoverPrimitive.Popup className="flex max-w-xs flex-col gap-2.5 menu-surface rounded-container p-2.5 text-sm text-popover-foreground outline-hidden">
                <p className="break-all">{text}</p>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="max-sm:h-8"
                  onClick={() => {
                    copy(text)
                  }}
                >
                  {copied ? t('actions.copied') : t('actions.copy')}
                </Button>
              </PopoverPrimitive.Popup>
            </PopoverPrimitive.Positioner>
          </PopoverPrimitive.Portal>
        </PopoverPrimitive.Root>
      ) : null}
    </>
  )
}

// ref: d3d3709a949e
