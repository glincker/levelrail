export interface TabSpan {
  left: number
  right: number
}

// Slack absorbs sub-pixel rounding so a fully visible tab is never reported hidden.
const EDGE_SLACK = 2

// True per tab when it is cut off by (or outside) the scrolled viewport.
export function tabsOutOfView(
  spans: TabSpan[],
  viewStart: number,
  viewEnd: number,
): boolean[] {
  return spans.map(
    (s) => s.left < viewStart - EDGE_SLACK || s.right > viewEnd + EDGE_SLACK,
  )
}

// Scroll offset that brings a tab fully into view with the least movement.
export function scrollToReveal(
  span: TabSpan,
  viewStart: number,
  viewEnd: number,
): number {
  if (span.left < viewStart) return span.left
  if (span.right > viewEnd) return span.right - (viewEnd - viewStart)
  return viewStart
}

// ref: 44b892b92e3b
