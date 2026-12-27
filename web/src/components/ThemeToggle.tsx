import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  MonitorGlassIcon,
  ContrastGlassIcon,
  MoonGlassIcon,
  SunGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from './ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './ui/dropdown-menu'
import { useTheme, type Theme } from './ThemeProvider'
import { PAGE_WIDTHS, setPageWidth, usePageWidth } from '@/lib/pageWidth'

const THEMES: { value: Theme; icon: UiIcon }[] = [
  { value: 'light', icon: SunGlassIcon },
  { value: 'dark', icon: MoonGlassIcon },
  { value: 'oled', icon: ContrastGlassIcon },
  { value: 'system', icon: MonitorGlassIcon },
]

export function SignedOutThemeSelector() {
  const { t } = useTranslation()
  const { theme, setTheme } = useTheme()
  const [drag, setDrag] = useState<number | null>(null)
  const selected = drag ?? THEMES.findIndex((item) => item.value === theme)
  return (
    <div
      role="group"
      aria-label={t('shell.theme.menu')}
      className="relative flex touch-pan-y select-none rounded-full border border-border bg-card p-0.5 shadow-(--glinr-elev-1)"
      onPointerDown={(event) => {
        if (!event.isPrimary || event.button !== 0) return
        const button = (event.target as Element).closest('button')
        if (!button) return
        event.currentTarget.setPointerCapture(event.pointerId)
        setDrag(Number(button.dataset.index))
      }}
      onPointerMove={(event) => {
        if (!event.currentTarget.hasPointerCapture(event.pointerId)) return
        const track = event.currentTarget
        const rect = track.getBoundingClientRect()
        const ratio = (event.clientX - rect.left) / rect.width
        const position =
          getComputedStyle(track).direction === 'rtl' ? 1 - ratio : ratio
        setDrag(
          Math.max(
            0,
            Math.min(THEMES.length - 1, Math.floor(position * THEMES.length)),
          ),
        )
      }}
      onPointerUp={(event) => {
        if (
          drag !== null &&
          event.currentTarget.hasPointerCapture(event.pointerId)
        ) {
          setTheme(THEMES[drag]!.value)
          setDrag(null)
        }
      }}
      onLostPointerCapture={() => setDrag(null)}
    >
      <span
        aria-hidden="true"
        className="pointer-events-none absolute start-0.5 top-0.5 size-8 rounded-full bg-foreground shadow-sm motion-safe:transition-transform motion-safe:duration-200 motion-safe:ease-out pointer-coarse:size-10 rtl:-translate-x-(--slide) ltr:translate-x-(--slide)"
        style={{ '--slide': `${selected * 100}%` } as React.CSSProperties}
      />
      {THEMES.map(({ value, icon: Icon }, index) => (
        <button
          key={value}
          data-index={index}
          data-selected={index === selected}
          type="button"
          title={t(`shell.theme.${value}`)}
          aria-label={t(`shell.theme.${value}`)}
          aria-pressed={theme === value}
          onClick={() => setTheme(value)}
          className="relative grid size-8 cursor-pointer place-items-center rounded-full text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring data-[selected=true]:text-background motion-safe:transition-colors pointer-coarse:size-10"
        >
          <Icon className="size-4" aria-hidden="true" />
        </button>
      ))}
    </div>
  )
}

export function ThemeToggle() {
  const { t } = useTranslation()
  const { theme, setTheme } = useTheme()
  const pageWidth = usePageWidth()
  const Current =
    THEMES.find((o) => o.value === theme)?.icon ?? MonitorGlassIcon
  const currentLabel = t(`shell.theme.${theme}`)

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            className="max-sm:size-10"
            aria-label={t('shell.theme.label', { theme: currentLabel })}
            title={t('shell.theme.label', { theme: currentLabel })}
          />
        }
      >
        <Current />
      </DropdownMenuTrigger>
      <DropdownMenuContent aria-label={t('shell.theme.menu')}>
        {THEMES.map(({ value, icon: ItemIcon }) => (
          <DropdownMenuItem key={value} onClick={() => setTheme(value)}>
            <ItemIcon size="1.4em" />
            <span className="flex-1">{t(`shell.theme.${value}`)}</span>
            {value === theme ? (
              <CheckGlassIcon size="1.4em" aria-hidden="true" />
            ) : null}
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        {PAGE_WIDTHS.map((w) => (
          <DropdownMenuItem key={w} onClick={() => setPageWidth(w)}>
            <span className="flex-1">{t(`shell.pageWidth.${w}`)}</span>
            {w === pageWidth ? (
              <CheckGlassIcon size="1.4em" aria-hidden="true" />
            ) : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
