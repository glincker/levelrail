import { useEffect, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

interface AddServerBarProps {
  /** The page banner: the bar only shows once it has scrolled out of view. */
  bannerRef: RefObject<HTMLElement | null>
  count: number
  /** top: sticky mini bar at wide widths. bottom: full width button at narrow widths. */
  placement: 'top' | 'bottom'
  onAdd: () => void
}

function useBannerHidden(bannerRef: RefObject<HTMLElement | null>): boolean {
  const [hidden, setHidden] = useState(false)
  useEffect(() => {
    const el = bannerRef.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(([entry]) => {
      setHidden(entry ? !entry.isIntersecting : false)
    })
    io.observe(el)
    return () => io.disconnect()
  }, [bannerRef])
  return hidden
}

// A dialog portals to body; watching its presence keeps the bar out from under it.
const MODAL_SELECTOR = '[role=dialog][aria-modal=true],[role=alertdialog]'
const dialogListeners = new Set<() => void>()
let dialogObserver: MutationObserver | null = null

// One observer shared by both bars; it disconnects with the last subscriber.
function subscribeDialog(listener: () => void): () => void {
  dialogListeners.add(listener)
  if (!dialogObserver) {
    dialogObserver = new MutationObserver(() => {
      dialogListeners.forEach((fn) => fn())
    })
    dialogObserver.observe(document.body, { childList: true })
  }
  return () => {
    dialogListeners.delete(listener)
    if (dialogListeners.size === 0) {
      dialogObserver?.disconnect()
      dialogObserver = null
    }
  }
}

function useDialogOpen(): boolean {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    const check = () => {
      setOpen(document.querySelector(MODAL_SELECTOR) !== null)
    }
    check()
    return subscribeDialog(check)
  }, [])
  return open
}

// Mount once per placement: sticky bottom only works as the last page child.
// Zero-height anchors keep the layout stable when the bar appears.
export function AddServerBar({
  bannerRef,
  count,
  onAdd,
  placement,
}: AddServerBarProps) {
  const { t } = useTranslation('nodes')
  const bannerHidden = useBannerHidden(bannerRef)
  const dialogOpen = useDialogOpen()
  const show = bannerHidden && !dialogOpen
  return (
    <>
      {show && placement === 'top' ? (
        <div
          role="region"
          aria-label={t('bar.label')}
          className="sticky top-2 z-20 -mb-(--glinr-page-gap) hidden h-0 @md:block"
        >
          <div className="flex items-center gap-3 rounded-(--glinr-radius-card) bg-card/80 px-4 py-2 shadow-(--glinr-elev-header) backdrop-blur">
            <span className="min-w-0 flex-1 truncate text-sm font-medium text-foreground">
              {t('list.cardTitle')}
            </span>
            <span className="text-sm text-muted-foreground">
              {t('list.count', { count })}
            </span>
            <Button size="sm" aria-haspopup="dialog" onClick={onAdd}>
              <PlusGlassIcon size="1.4em" />
              {t('list.addServer')}
            </Button>
          </div>
        </div>
      ) : null}
      {show && placement === 'bottom' ? (
        <div className="sticky bottom-[calc(0.75rem+env(safe-area-inset-bottom))] z-20 -mt-(--glinr-page-gap) h-0 @md:hidden">
          <Button
            aria-haspopup="dialog"
            className="absolute inset-x-0 bottom-0 w-full shadow-(--glinr-elev-3)"
            onClick={onAdd}
          >
            <PlusGlassIcon size="1.4em" />
            {t('list.addServer')}
          </Button>
        </div>
      ) : null}
    </>
  )
}
