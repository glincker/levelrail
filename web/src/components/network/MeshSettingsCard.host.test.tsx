import { describe, expect, it } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { MeshSettings } from '../../queries/meshSettings'
import { AgentAddressForm } from './MeshSettingsCard'

const settings = { agent_addr: 'cp.example.com:9443' } as MeshSettings

describe('AgentAddressForm host', () => {
  it('flags a URL or host:port before submit and keeps the input', () => {
    renderWithQueryI18n(<AgentAddressForm settings={settings} />)
    const input = screen.getByRole('textbox')
    const save = screen.getByRole('button', { name: 'Save address' })

    for (const bad of ['https://h:8443', 'h:8443']) {
      fireEvent.change(input, { target: { value: bad } })
      expect(input).toHaveValue(bad)
      expect(screen.getByRole('alert')).toHaveTextContent('without a scheme')
      expect(save).toBeDisabled()
    }
    for (const good of ['h.example.com', '2001:db8::1', '']) {
      fireEvent.change(input, { target: { value: good } })
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
      expect(save).toBeEnabled()
    }
  })
})
