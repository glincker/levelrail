// Roving-tabindex tab behaviour for the docs tab groups rendered by
// mintlifyTags.ts; delegated from DocsRenderer, so no per-tab listeners.
function tabsOf(tab: HTMLElement): HTMLElement[] {
  const list = tab.closest('[role="tablist"]')
  return list
    ? Array.from(list.querySelectorAll<HTMLElement>('[role="tab"]'))
    : []
}

export function activateDocsTab(tab: HTMLElement): void {
  for (const other of tabsOf(tab)) {
    const selected = other === tab
    other.setAttribute('aria-selected', String(selected))
    other.tabIndex = selected ? 0 : -1
    const panel = other.ownerDocument.getElementById(
      other.getAttribute('aria-controls') ?? '',
    )
    if (panel) panel.hidden = !selected
  }
}

// Returns true when the key was a tab-list navigation key and was handled.
export function handleDocsTabKey(tab: HTMLElement, key: string): boolean {
  const tabs = tabsOf(tab)
  const at = tabs.indexOf(tab)
  if (at < 0) return false
  let next = -1
  if (key === 'ArrowRight') next = (at + 1) % tabs.length
  else if (key === 'ArrowLeft') next = (at - 1 + tabs.length) % tabs.length
  else if (key === 'Home') next = 0
  else if (key === 'End') next = tabs.length - 1
  const target = tabs[next]
  if (!target) return false
  activateDocsTab(target)
  target.focus()
  return true
}

// ref: ce67a4054c0e
