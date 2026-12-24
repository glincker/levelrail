import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { copyText } from './clipboard'

function setClipboard(value: unknown) {
  Object.defineProperty(navigator, 'clipboard', { value, configurable: true })
}

describe('copyText', () => {
  const add = vi.spyOn(toast, 'add')

  afterEach(() => {
    add.mockClear()
    Reflect.deleteProperty(document, 'execCommand')
    Reflect.deleteProperty(navigator, 'clipboard')
    document.body.innerHTML = ''
  })

  it('falls back inside the open dialog when there is no clipboard API', async () => {
    setClipboard(undefined)
    const dialog = document.createElement('div')
    dialog.setAttribute('role', 'dialog')
    document.body.append(dialog)
    let selected: { inDialog: boolean; text: string } | undefined
    document.execCommand = vi.fn(() => {
      const area = document.activeElement as HTMLTextAreaElement
      selected = { inDialog: dialog.contains(area), text: area.value }
      return true
    })
    const onCopied = vi.fn()

    await expect(copyText('secret-link', onCopied)).resolves.toBe(true)
    expect(selected).toEqual({ inDialog: true, text: 'secret-link' })
    expect(dialog.querySelector('textarea')).toBeNull()
    expect(onCopied).toHaveBeenCalledOnce()
    expect(add).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'success' }),
    )
  })

  it('reports failure with the text when nothing can copy', async () => {
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error('denied')) })
    const onCopied = vi.fn()

    await expect(copyText('abc', onCopied)).resolves.toBe(false)
    expect(onCopied).not.toHaveBeenCalled()
    expect(add).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'error', timeout: 0 }),
    )
  })

  it('keeps secret text out of the failure toast', async () => {
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error('denied')) })

    await copyText('secret-link', undefined, { secretFailureTitle: 'No copy' })
    expect(add).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'No copy', description: undefined }),
    )
  })
})
