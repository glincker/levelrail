import { render, screen } from '@testing-library/react'
import { useForm } from 'react-hook-form'
import { describe, expect, it, vi } from 'vitest'
import { ProbeFields, type HealthFormValues } from './ProbeFields'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../queries/healthPresets', () => ({
  useHealthPresets: () => undefined,
}))

const probe = {
  enabled: true,
  useExec: false,
  useTcp: false,
  https: false,
  tlsSkipVerify: false,
  followRedirects: false,
  execCommand: '',
  headers: [],
  path: '/healthz',
  expectedStatus: '',
  host: '',
  intervalSeconds: '15',
  timeoutSeconds: '4',
  failures: '',
  port: '',
}

function Harness() {
  const form = useForm<HealthFormValues>({
    defaultValues: {
      readiness: probe,
      liveness: probe,
      startup: probe,
    },
  })
  return (
    <ProbeFields
      title="Readiness"
      fieldPrefix="readiness"
      control={form.control}
      register={form.register}
      setValue={form.setValue}
      formState={form.formState}
    />
  )
}

describe('ProbeFields', () => {
  it('reads interval, timeout and threshold on the closed button', () => {
    render(<Harness />)
    const toggle = screen.getByRole('button', {
      name: /^probeForm\.advanced/,
    })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle.textContent).toContain('probeForm.interval: 15')
    expect(toggle.textContent).toContain('probeForm.timeout: 4')
    expect(toggle.textContent).toContain('probeForm.failures: 3')
  })
})
