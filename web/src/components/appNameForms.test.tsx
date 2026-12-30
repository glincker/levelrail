import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import newApp from '../locales/en/newApp.json'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { CreateComposeFields } from './CreateComposeFields'
import { TemplateNameDialog } from './templates/TemplateNameDialog'
import { ZipAppPublisher } from './dropdeploy/ZipAppPublisher'

function wrap(ui: React.ReactElement) {
  return render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        {ui}
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('app name rule in create forms', () => {
  it('explains a leading digit on the compose form', async () => {
    wrap(<CreateComposeFields open onCreated={vi.fn()} />)
    fireEvent.input(document.getElementById('compose-app-name') as Element, {
      target: { value: '1app' },
    })
    expect(await screen.findByText(newApp.fields.nameFormat)).toBeTruthy()
  })

  it('blocks a template name that starts with a digit', async () => {
    const deploy = {
      template: { id: '1app', name: 'One' },
      isPending: false,
      error: null,
      close: vi.fn(),
      submit: vi.fn(),
    } as unknown as Parameters<typeof TemplateNameDialog>[0]['deploy']
    wrap(<TemplateNameDialog deploy={deploy} />)
    expect(await screen.findByText(newApp.fields.nameFormat)).toBeTruthy()
  })

  it('explains the name on zip publish', async () => {
    wrap(<ZipAppPublisher />)
    fireEvent.change(document.querySelector('input[type="file"]') as Element, {
      target: { files: [new File(['x'], '1app.zip')] },
    })
    expect(await screen.findByText(newApp.fields.nameFormat)).toBeTruthy()
  })
})
