import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
} from 'react'
import { createPortal } from 'react-dom'
import {
  ArrowRightGlassIcon,
  ArrowUpRightGlassIcon,
  ChevronRightGlassIcon,
  InfoGlassIcon,
  LightbulbGlassIcon,
  StickyNoteGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import '../styles/docsMintlify.css'
import { activateDocsTab, handleDocsTabKey } from '../lib/docsTabs'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { renderDocsMarkdown } from '../lib/renderDocsMarkdown'
import { renderMermaidDiagrams } from '../lib/renderMermaidDiagrams'
import type { DocsManifest } from '../types/docs'

const ICONS = {
  note: StickyNoteGlassIcon,
  info: InfoGlassIcon,
  tip: LightbulbGlassIcon,
  warning: TriangleAlertGlassIcon,
  arrow: ArrowRightGlassIcon,
  external: ArrowUpRightGlassIcon,
  chevron: ChevronRightGlassIcon,
} as const

function DocsIcon({ name }: { name: string }) {
  const Icon = ICONS[name as keyof typeof ICONS]
  return Icon ? <Icon className="size-5" /> : null
}

// Renders one bundled doc's raw markdown as sanitized-by-construction HTML
// (marked's own escaping, plus every dynamic string this app injects
// itself, escaped in vitepressContainers.ts): first-party content shipped
// in this repo, never user input, so no separate HTML sanitizer is
// pulled in for this. Must not be reused for anything that renders
// untrusted markdown.
export function DocsRenderer({
  markdown,
  currentFile,
  manifest,
  docsBaseUrl,
}: {
  markdown: string
  currentFile: string
  manifest: DocsManifest
  docsBaseUrl: string
}) {
  const navigate = useNavigate()
  const { t, i18n } = useTranslation('help')
  const copyLabel = t('code.copy')
  const copiedLabel = t('code.copied')
  const containerRef = useRef<HTMLDivElement>(null)
  const language = i18n.resolvedLanguage
  // The language is a dependency because callout labels are translated
  // while the HTML string is built.
  const html = useMemo(
    () => renderDocsMarkdown(markdown, currentFile, manifest, docsBaseUrl),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- language re-translates callout labels
    [markdown, currentFile, manifest, docsBaseUrl, language],
  )
  const [iconSlots, setIconSlots] = useState<{ el: Element; name: string }[]>(
    [],
  )

  // Icons are React components, so the HTML string carries empty slots that
  // are filled here through portals after each render.
  useEffect(() => {
    const container = containerRef.current
    if (!container) return
    setIconSlots(
      Array.from(container.querySelectorAll('[data-docs-icon]')).map((el) => ({
        el,
        name: el.getAttribute('data-docs-icon') ?? '',
      })),
    )
  }, [html])

  // Mermaid needs a live DOM node to measure and render into, so it runs
  // here rather than in renderDocsMarkdown. Re-runs on theme toggle too
  // (light/dark are separate mermaid themes, not automatic) via a
  // MutationObserver on the <html> class, the same signal ThemeProvider
  // itself writes to.
  useEffect(() => {
    const container = containerRef.current
    if (!container) return

    let generation = 0
    const renderForCurrentTheme = () => {
      const myGeneration = ++generation
      const isDark = document.documentElement.classList.contains('dark')
      void renderMermaidDiagrams(
        container,
        isDark,
        () => myGeneration === generation,
      )
    }

    renderForCurrentTheme()

    const observer = new MutationObserver(renderForCurrentTheme)
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class'],
    })
    return () => {
      observer.disconnect()
    }
  }, [html])

  // Every code block gets a copy button: the page is the offline emergency
  // copy, where commands are pasted into a terminal.
  useEffect(() => {
    const container = containerRef.current
    if (!container) return
    const timers: number[] = []
    for (const pre of container.querySelectorAll('pre')) {
      if (pre.querySelector('[data-docs-copy]')) continue
      pre.classList.add('relative')
      const btn = document.createElement('button')
      btn.type = 'button'
      btn.dataset.docsCopy = 'true'
      btn.textContent = copyLabel
      btn.className =
        'absolute right-2 top-2 rounded border border-border bg-background px-1.5 py-0.5 text-xs text-muted-foreground opacity-0 transition-opacity hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100'
      pre.classList.add('group')
      btn.addEventListener('click', () => {
        const code = pre.querySelector('code')?.textContent ?? pre.textContent
        void navigator.clipboard
          .writeText((code ?? '').trim())
          .then(() => {
            btn.textContent = copiedLabel
            timers.push(
              window.setTimeout(() => {
                btn.textContent = copyLabel
              }, 1500),
            )
          })
          .catch(() => undefined)
      })
      pre.appendChild(btn)
    }
    return () => {
      for (const id of timers) window.clearTimeout(id)
    }
  }, [html, copyLabel, copiedLabel])

  // The rendered anchors are real <a> elements, so keyboard activation
  // (Enter) already reaches them natively; this delegates both a click
  // and a keyboard-triggered click on one of them to the router instead
  // of a full page navigation.
  function internalHrefFromTarget(target: EventTarget | null): string | null {
    if (!(target instanceof Element)) return null
    const anchor = target.closest('a[data-internal-doc="true"]')
    if (!(anchor instanceof HTMLAnchorElement)) return null
    return anchor.getAttribute('href')
  }

  function handleClick(event: MouseEvent<HTMLDivElement>) {
    if (event.target instanceof Element) {
      const tab = event.target.closest('[role="tab"]')
      if (tab instanceof HTMLElement) {
        activateDocsTab(tab)
        return
      }
    }
    const href = internalHrefFromTarget(event.target)
    if (!href) return
    event.preventDefault()
    void navigate({ to: href })
  }

  function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (
      event.target instanceof HTMLElement &&
      event.target.matches('[role="tab"]')
    ) {
      if (handleDocsTabKey(event.target, event.key)) event.preventDefault()
      return
    }
    if (event.key !== 'Enter') return
    const href = internalHrefFromTarget(event.target)
    if (!href) return
    event.preventDefault()
    void navigate({ to: href })
  }

  return (
    <>
      <div
        ref={containerRef}
        className="prose-docs max-w-[72ch] text-[14.5px] leading-[1.7] text-foreground [&_code]:rounded [&_code]:bg-muted [&_code]:px-1 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs [&_h2]:mt-8 [&_h2]:mb-3 [&_h2]:text-lg [&_h3]:mt-6 [&_h3]:mb-2 [&_h3]:text-base [&_li]:my-1 [&_ol]:my-3 [&_ol]:list-decimal [&_ol]:pl-5 [&_p]:my-3 [&_pre]:my-3 [&_pre]:max-w-full [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-muted [&_pre]:p-3 [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_table]:my-3 [&_table]:block [&_table]:w-full [&_table]:overflow-x-auto [&_td]:border [&_td]:border-border [&_td]:p-2 [&_th]:border [&_th]:border-border [&_th]:p-2 [&_th]:text-left [&_ul]:my-3 [&_ul]:list-disc [&_ul]:pl-5"
        onClick={handleClick}
        onKeyDown={handleKeyDown}
        dangerouslySetInnerHTML={{ __html: html }}
      />
      {iconSlots.map(({ el, name }, i) =>
        createPortal(<DocsIcon name={name} />, el, `${name}-${i}`),
      )}
    </>
  )
}
