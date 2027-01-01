import { fireEvent, render, screen, within } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { ThemeProvider } from '@/components/ThemeProvider'
import { getAppearance, resetAppearance } from '@/lib/appearance'
import { getDensity } from '@/lib/density'
import { AppearanceSettings } from './AppearanceSettings'

function setup() {
  return render(
    <AllI18n>
      <ThemeProvider>
        <AppearanceSettings />
      </ThemeProvider>
    </AllI18n>,
  )
}

const openTab = (name: string) =>
  fireEvent.click(screen.getByRole('tab', { name }))

beforeEach(() => {
  localStorage.clear()
  resetAppearance()
})

// A six digit color a person could paste; appending two digits makes the invalid form.
const PASTED = '#ffff66'

describe('AppearanceSettings presets', () => {
  it('marks the default preset active on a fresh profile', () => {
    setup()
    expect(
      screen
        .getByRole('button', { name: /^Default/ })
        .getAttribute('aria-pressed'),
    ).toBe('true')
    expect(screen.queryByText('Custom')).toBeNull()
  })

  it('applies a preset on click and marks it pressed', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: /^OLED/ }))
    expect(getAppearance().darkBase).toBe('black')
    expect(
      screen
        .getByRole('button', { name: /^OLED/ })
        .getAttribute('aria-pressed'),
    ).toBe('true')
    expect(
      screen
        .getByRole('button', { name: /^Default/ })
        .getAttribute('aria-pressed'),
    ).toBe('false')
  })

  it('shows Custom after changing one value, and Reset restores default', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: /^OLED/ }))
    openTab('Type')
    fireEvent.click(screen.getAllByRole('radio', { name: /^Rounded/ })[0]!)
    openTab('Presets')
    expect(screen.getByText('Custom')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Reset to defaults' }))
    expect(getDensity()).toBe('compact')
    expect(screen.queryByText('Custom')).toBeNull()
  })

  it('tries two curated palettes and Undo restores the mix before the first', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: /^Midnight/ }))
    expect(getAppearance()).toMatchObject({
      darkBase: 'midnight',
      accent: 'violet',
    })
    fireEvent.click(screen.getByRole('button', { name: /^Daylight/ }))
    expect(getAppearance()).toMatchObject({ lightBase: 'cool' })
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(getAppearance()).toMatchObject({ darkBase: 'soft', accent: 'teal' })
    expect(
      screen
        .getByRole('button', { name: /^Default/ })
        .getAttribute('aria-pressed'),
    ).toBe('true')
    expect(screen.queryByRole('button', { name: 'Undo' })).toBeNull()
  })
})

describe('AppearanceSettings personalization', () => {
  it('moves text size with the slider and the quick picks', () => {
    setup()
    openTab('Type')
    fireEvent.change(screen.getByRole('slider', { name: 'Text size' }), {
      target: { value: '125' },
    })
    expect(getAppearance().textSize).toBe(125)
    for (const n of [90, 100, 110]) {
      fireEvent.click(screen.getByRole('button', { name: `${n}%` }))
      expect(getAppearance().textSize).toBe(n)
    }
  })

  it('rejects an invalid custom hex and keeps the stored color', () => {
    setup()
    fireEvent.click(screen.getByRole('radio', { name: /^Custom/ }))
    const before = getAppearance().accentCustom
    const hex = screen.getByRole('textbox', { name: 'Hex color' })
    fireEvent.change(hex, { target: { value: '#12zz' } })
    expect(hex.getAttribute('aria-invalid')).toBe('true')
    expect(screen.getByRole('alert')).toBeTruthy()
    expect(getAppearance().accentCustom).toBe(before)
  })

  it('adjusts a low contrast custom accent and says so', () => {
    setup()
    fireEvent.click(screen.getByRole('radio', { name: /^Custom/ }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Hex color' }), {
      target: { value: PASTED },
    })
    expect(getAppearance().accentCustom).toBe(PASTED)
    expect(screen.getByText('Adjusted for readability')).toBeTruthy()
    expect(
      document.documentElement.style.getPropertyValue('--glinr-accent-light'),
    ).toMatch(/^oklch\(0\.[0-5]/)
  })

  it('writes the reduce motion attribute', () => {
    setup()
    openTab('Look and background')
    fireEvent.click(screen.getByRole('radio', { name: /^Reduce/ }))
    expect(document.documentElement.getAttribute('data-motion')).toBe('on')
  })
})

describe('AppearanceSettings personalization', () => {
  it('changes corner roundness and shows Custom, then Reset clears it', () => {
    setup()
    openTab('Layout')
    fireEvent.click(screen.getByRole('radio', { name: /^Sharp/ }))
    expect(getAppearance().radius).toBe('sharp')
    expect(document.documentElement.getAttribute('data-radius')).toBe('sharp')
    openTab('Presets')
    expect(screen.getByText('Custom')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Reset to defaults' }))
    expect(getAppearance().radius).toBe('normal')
    expect(screen.queryByText('Custom')).toBeNull()
  })

  it('sets high contrast and shows the sample line', () => {
    setup()
    openTab('Color')
    expect(screen.getByText('Muted text sample')).toBeTruthy()
    fireEvent.click(screen.getByRole('radio', { name: /^On/ }))
    expect(getAppearance().contrast).toBe('on')
  })

  it('picks a code font and moves the code size slider', () => {
    setup()
    openTab('Type')
    fireEvent.click(screen.getByRole('radio', { name: /^Menlo/ }))
    expect(getAppearance().codeFont).toBe('menlo')
    fireEvent.change(screen.getByRole('slider', { name: 'Code size' }), {
      target: { value: '15' },
    })
    expect(getAppearance().codeSize).toBe(15)
    fireEvent.click(screen.getByRole('button', { name: 'Reset size' }))
    expect(getAppearance().codeSize).toBe(13)
  })

  it('shows the content width slider only for the custom width', () => {
    setup()
    openTab('Layout')
    expect(screen.queryByRole('slider', { name: 'Content width' })).toBeNull()
    fireEvent.click(screen.getByRole('radio', { name: /^Exact width/ }))
    fireEvent.change(screen.getByRole('slider', { name: 'Content width' }), {
      target: { value: '1000' },
    })
    expect(getAppearance().contentWidth).toBe(1000)
    expect(document.documentElement.getAttribute('data-width')).toBe('custom')
  })
})

describe('AppearanceSettings deep links', () => {
  it('opens the tab holding the linked row', () => {
    render(
      <AllI18n>
        <ThemeProvider>
          <AppearanceSettings hash="list-keys" />
        </ThemeProvider>
      </AllI18n>,
    )
    expect(
      screen.getByRole('tab', { name: 'Layout' }).getAttribute('aria-selected'),
    ).toBe('true')
  })
})

describe('AppearanceSettings live preview and drafts', () => {
  it('opens the background link and previews the chosen gradient only in the glass look', () => {
    render(
      <AllI18n>
        <ThemeProvider>
          <AppearanceSettings hash="background" />
        </ThemeProvider>
      </AllI18n>,
    )
    const preview = screen.getByRole('group', { name: 'Live preview' })
    fireEvent.click(screen.getByRole('radio', { name: /^Horizon/ }))
    expect(preview).toHaveAttribute('data-backdrop-sample', 'horizon')
    fireEvent.click(screen.getByRole('radio', { name: /^Restrained/ }))
    expect(preview).toHaveAttribute('data-backdrop-sample', 'plain')
    expect(getAppearance().backdrop).toBe('horizon')
    openTab('Color')
    fireEvent.click(screen.getByRole('radio', { name: /^On/ }))
    openTab('Look and background')
    fireEvent.click(screen.getByRole('radio', { name: /^Glass-forward/ }))
    expect(preview).toHaveAttribute('data-backdrop-sample', 'plain')
  })

  it('describes invalid pasted colors and lets Escape restore the last valid value', () => {
    setup()
    fireEvent.click(screen.getByRole('radio', { name: /^Custom/ }))
    const hex = screen.getByRole('textbox', { name: 'Hex color' })
    const saved = getAppearance().accentCustom
    expect(hex).not.toHaveAttribute('maxlength')
    fireEvent.change(hex, { target: { value: `${PASTED}ff` } })
    expect(hex).toHaveAttribute(
      'aria-describedby',
      screen.getByRole('alert').id,
    )
    expect(getAppearance().accentCustom).toBe(saved)
    fireEvent.keyDown(hex, { key: 'Escape' })
    expect(hex).toHaveValue(saved)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('ignores the stored custom width after returning to the default width', () => {
    setup()
    openTab('Layout')
    fireEvent.click(screen.getByRole('radio', { name: /^Exact width/ }))
    const slider = screen.getByRole('slider', { name: 'Content width' })
    fireEvent.change(slider, { target: { value: '1000' } })
    expect(slider).toHaveAttribute('aria-valuetext', '1000px')
    const widths = screen.getByRole('radiogroup', { name: 'Page width' })
    fireEvent.click(within(widths).getByRole('radio', { name: /^Comfortable/ }))
    openTab('Presets')
    expect(screen.getByRole('button', { name: /^Default/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    )
    expect(getAppearance().contentWidth).toBe(1000)
  })

  it('discards the preset undo history on an explicit reset', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: /^Midnight/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Reset to defaults' }))
    expect(screen.queryByRole('button', { name: 'Undo' })).toBeNull()
  })
})
