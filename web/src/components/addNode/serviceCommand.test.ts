import { describe, expect, it } from 'vitest'
import { serviceInstallCommand } from './serviceCommand'

const base = { token: 'tok_1', addr: 'cp.example.com:9443' }

describe('serviceInstallCommand', () => {
  it('fills every part and passes the token on stdin', () => {
    const cmd = serviceInstallCommand({
      ...base,
      fingerprint: 'ab12',
      name: 'worker-2',
      mesh: true,
      version: '2.1.0',
    })
    expect(cmd).toContain("printf '%s' 'tok_1' | sudo sh install-agent.sh")
    expect(cmd).toContain(
      '--server cp.example.com:9443 --token-stdin --ca-fingerprint ab12 --name worker-2 --mesh --version v2.1.0',
    )
    expect(cmd).not.toContain('--token tok_1')
  })

  it('omits the version when it is not a release', () => {
    for (const version of ['dev', 'v2.1.0-4-gabc1234', undefined]) {
      expect(serviceInstallCommand({ ...base, version })).not.toContain(
        '--version',
      )
    }
  })

  it('builds nothing from an unvalidated address', () => {
    for (const addr of ['', 'cp;id', 'cp example', '-x:9443', '$(id):9443']) {
      expect(serviceInstallCommand({ ...base, addr })).toBeNull()
    }
  })
})
