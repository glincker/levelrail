import { useContext, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { stripRunPrefix } from '../../hooks/useRunLiveFeedback'
import { BrandContext } from '../../lib/brandContext'
import { MAIN_CONTENT_ID } from './SkipLink'
import { usePageTitle } from './pageTitleStore'

// Focus ring only for keyboard users, so mouse navigation looks unchanged.
const HEADING_FOCUS_CLASSES = [
  'outline-none',
  'focus-visible:outline-2',
  'focus-visible:outline-offset-2',
  'focus-visible:outline-ring',
]

// Announces the new page title politely and moves focus to the page heading
// after a route change. The first load and an open palette are left alone.
export function RouteAnnouncer({
  pathname,
  paused = false,
}: {
  pathname: string
  paused?: boolean
}) {
  const { t } = useTranslation()
  const title = usePageTitle()
  const [message, setMessage] = useState('')
  const lastPath = useRef(pathname)
  const pendingFocus = useRef(false)
  const lastTitle = useRef<string | null>(null)
  const product = useContext(BrandContext)?.Name ?? ''
  const written = useRef('')

  useEffect(() => {
    if (!product) return
    const current = stripRunPrefix(document.title)
    // A page that named itself more specifically (usePageTitle) keeps its title.
    if (current !== product && current !== written.current) return
    const next = title ? `${title} - ${product}` : product
    written.current = next
    if (current !== next) document.title = next
  }, [title, product, pathname])

  useEffect(() => {
    if (lastPath.current === pathname) return
    lastPath.current = pathname
    pendingFocus.current = true
  }, [pathname])

  useEffect(() => {
    if (!title) return
    const first = lastTitle.current === null
    const changed = lastTitle.current !== title
    lastTitle.current = title
    if (first || paused) return
    if (changed) setMessage(t('shell.routeAnnounced', { title }))
    if (!pendingFocus.current) return
    const heading = document
      .getElementById(MAIN_CONTENT_ID)
      ?.querySelector<HTMLElement>('h1')
    pendingFocus.current = false
    if (!heading) return
    heading.tabIndex = -1
    heading.classList.add(...HEADING_FOCUS_CLASSES)
    heading.focus({ preventScroll: true })
  }, [title, paused, pathname, t])

  return (
    <div role="status" aria-live="polite" className="sr-only">
      {message}
    </div>
  )
}

// ref: f1e675069b02
