// DEV only: applies theme, viewport and motion straight to <html>, mirroring what the app's own providers write.
import { setDensity, type Density } from '../../lib/density'
import { VIEWPORTS, type Viewport } from '../state'

export type DevTheme = 'light' | 'dark' | 'oled'
const THEME_KEY = 'levelrail-theme'
const OLED_LINK_ID = 'levelrail-oled-css'
const VIEWPORT_STYLE_ID = 'lr-dev-viewport-style'

export function applyTheme(theme: DevTheme): void {
  if (theme === 'oled' && !document.getElementById(OLED_LINK_ID)) {
    const link = document.createElement('link')
    link.id = OLED_LINK_ID
    link.rel = 'stylesheet'
    link.href = '/glinr.oled.css'
    document.head.appendChild(link)
  }
  document.documentElement.classList.toggle('dark', theme !== 'light')
  document.documentElement.classList.toggle('oled', theme === 'oled')
  localStorage.setItem(THEME_KEY, theme)
}

export function currentTheme(): DevTheme {
  const root = document.documentElement.classList
  if (root.contains('oled')) return 'oled'
  return root.contains('dark') ? 'dark' : 'light'
}

export function applyMotion(reduced: boolean): void {
  document.documentElement.setAttribute('data-motion', reduced ? 'on' : 'off')
}

export function applyDensity(value: Density): void {
  setDensity(value)
}

// Narrows the document width with a class; media queries still follow the real window.
export function applyViewport(width: Viewport): void {
  let style = document.getElementById(VIEWPORT_STYLE_ID)
  if (!style) {
    style = document.createElement('style')
    style.id = VIEWPORT_STYLE_ID
    document.head.appendChild(style)
  }
  style.textContent = VIEWPORTS.map(
    (w) =>
      `html.lr-dev-vw-${w} { max-width: ${w}px; margin-inline: auto; box-shadow: 0 0 0 1px gray; }`,
  ).join('\n')
  for (const w of VIEWPORTS)
    document.documentElement.classList.toggle(`lr-dev-vw-${w}`, w === width)
}
