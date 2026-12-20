// DEV only: bottom-left handle that opens scenario, viewport, locale, theme, motion, density and debugger controls.
import { useEffect, useId, useState, type ReactNode } from 'react'
import { SettingsGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { SCENARIO_NAMES, type ScenarioName } from '../fixtures/scenarios'
import {
  PREFS_KEY,
  VIEWPORTS,
  readPrefs,
  writePrefs,
  type Viewport,
} from '../state'
import { SUPPORTED_LANGUAGES } from '../../i18n/supported'
import { PSEUDO_LOCALE } from '../../i18n/pseudo'
import { getDensity, type Density } from '../../lib/density'
import {
  applyDensity,
  applyMotion,
  applyTheme,
  applyViewport,
  currentTheme,
  type DevTheme,
} from './appearance'
import { startDebugger, type ScanSummary } from './debugger'

interface Props {
  scenario: ScenarioName | null
  onScenario: (next: ScenarioName | 'off') => void
  changeLocale: (code: string) => void
  locale: string
}

const LOCALES = [...SUPPORTED_LANGUAGES, PSEUDO_LOCALE]
const SELECT_CLASS =
  'h-7 rounded-md border border-border bg-background px-1.5 text-xs text-foreground'

function Row({ label, children }: { label: string; children: ReactNode }) {
  const id = useId()
  return (
    <div className="flex items-center justify-between gap-3">
      <label htmlFor={id} className="text-xs text-muted-foreground">
        {label}
      </label>
      <div id={id} className="flex items-center">
        {children}
      </div>
    </div>
  )
}

export function DevToolbar({
  scenario,
  onScenario,
  changeLocale,
  locale,
}: Props) {
  const [open, setOpen] = useState(false)
  const [prefs, setPrefs] = useState(() => readPrefs(localStorage))
  const [theme, setThemeState] = useState<DevTheme>(currentTheme)
  const [reduced, setReduced] = useState(false)
  const [density, setDensityState] = useState<Density>(getDensity)
  const [scan, setScan] = useState<ScanSummary | null>(null)

  useEffect(() => {
    applyViewport(prefs.viewport)
    localStorage.setItem(PREFS_KEY, JSON.stringify({ ...prefs }))
  }, [prefs])

  useEffect(() => {
    if (!prefs.debugger) return
    return startDebugger(setScan)
  }, [prefs.debugger])

  const update = (next: Partial<typeof prefs>) => {
    const merged = { ...prefs, ...next }
    writePrefs(localStorage, merged)
    setPrefs(merged)
  }
  const shown = prefs.debugger ? scan : null
  const tall = shown !== null && shown.screens > 1.01

  return (
    <div
      data-lr-dev
      className="fixed bottom-3 left-3 z-[2147483000] flex flex-col items-start gap-2"
    >
      {open && (
        <div
          role="dialog"
          aria-label={'Dev scenario toolkit'}
          className="flex w-64 flex-col gap-2 rounded-lg border border-border bg-popover p-3 text-popover-foreground shadow-lg"
        >
          <Row label={'Scenario'}>
            <select
              className={SELECT_CLASS}
              value={scenario ?? 'off'}
              onChange={(e) =>
                onScenario(e.target.value as ScenarioName | 'off')
              }
            >
              <option value="off">off (live API)</option>
              {SCENARIO_NAMES.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          </Row>
          <Row label={'Width'}>
            <select
              className={SELECT_CLASS}
              value={prefs.viewport}
              onChange={(e) =>
                update({ viewport: Number(e.target.value) as Viewport })
              }
            >
              <option value={0}>full</option>
              {VIEWPORTS.map((w) => (
                <option key={w} value={w}>
                  {w}
                </option>
              ))}
            </select>
          </Row>
          <Row label={'Locale'}>
            <select
              className={SELECT_CLASS}
              value={locale}
              onChange={(e) => changeLocale(e.target.value)}
            >
              {LOCALES.map((l) => (
                <option key={l} value={l}>
                  {l === PSEUDO_LOCALE ? `${l} (pseudo)` : l}
                </option>
              ))}
            </select>
          </Row>
          <Row label={'Theme'}>
            <select
              className={SELECT_CLASS}
              value={theme}
              onChange={(e) => {
                const t = e.target.value as DevTheme
                applyTheme(t)
                setThemeState(t)
              }}
            >
              <option value="light">light</option>
              <option value="dark">dark</option>
              <option value="oled">{'OLED'}</option>
            </select>
          </Row>
          <Row label={'Density'}>
            <select
              className={SELECT_CLASS}
              value={density}
              onChange={(e) => {
                const d = e.target.value as Density
                applyDensity(d)
                setDensityState(d)
              }}
            >
              <option value="compact">compact</option>
              <option value="comfortable">comfortable</option>
            </select>
          </Row>
          <Row label={'Reduced motion'}>
            <input
              type="checkbox"
              checked={reduced}
              onChange={(e) => {
                applyMotion(e.target.checked)
                setReduced(e.target.checked)
              }}
            />
          </Row>
          <Row label={'Overflow debugger'}>
            <input
              type="checkbox"
              checked={prefs.debugger}
              onChange={(e) => update({ debugger: e.target.checked })}
            />
          </Row>
          {shown && (
            <p className="text-xs text-muted-foreground" aria-live="polite">
              overflow {shown.overflow} / gaps {shown.gaps} / sparse{' '}
              {shown.sparse}
            </p>
          )}
          <a className="text-xs text-primary underline" href="/dev/design">
            Open /dev/design
          </a>
        </div>
      )}
      <div className="flex items-center gap-2">
        <button
          type="button"
          aria-label={open ? 'Close dev toolkit' : 'Open dev toolkit'}
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
          className="flex size-7 max-sm:size-8 items-center justify-center rounded-full border border-border bg-popover text-muted-foreground opacity-70 shadow-sm hover:opacity-100 focus-visible:opacity-100"
        >
          {open ? (
            <XGlassIcon className="size-3.5" />
          ) : (
            <SettingsGlassIcon className="size-3.5" />
          )}
        </button>
        {scenario && (
          <span className="rounded-full bg-popover px-2 py-0.5 text-xs text-muted-foreground ring-1 ring-border">
            {`SCENARIO: ${scenario}`}
          </span>
        )}
        {tall && (
          <span
            className="rounded-full bg-destructive px-2 py-0.5 text-xs text-destructive-foreground"
            role="status"
          >
            {shown.screens.toFixed(1)} screens
          </span>
        )}
      </div>
    </div>
  )
}
