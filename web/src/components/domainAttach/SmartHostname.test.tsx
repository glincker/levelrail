import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { SmartHostname } from './SmartHostname'
import { firstFreeHost } from './smartHost'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('firstFreeHost', () => {
  it('skips relative, fully qualified and dotted record names', () => {
    expect(
      firstFreeHost('My_App', 'example.com.', [
        'my-app',
        'my-app-2.example.com.',
      ]),
    ).toBe('my-app-3.example.com')
  })

  it('falls back to app without a label', () => {
    expect(firstFreeHost('', 'example.com', [])).toBe('app.example.com')
  })
})

function stub(zones: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const body = url.includes('/records')
        ? { records: [{ name: 'web.example.com' }] }
        : url.startsWith('/api/v1/dns/zones')
          ? { zones }
          : []
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
}

describe('SmartHostname', () => {
  it('offers the first free name and hands it over', async () => {
    stub([{ id: '1', name: 'example.com', provider: 'cloudflare' }])
    const onPick = vi.fn()
    renderWithQueryI18n(<SmartHostname label="web" value="" onPick={onPick} />)
    fireEvent.click(
      await screen.findByRole('button', { name: /web-2\.example\.com/ }),
    )
    expect(onPick).toHaveBeenCalledWith('web-2.example.com')
  })

  it('stays hidden without a zone', () => {
    stub([])
    renderWithQueryI18n(<SmartHostname label="web" value="" onPick={vi.fn()} />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
