import { describe, expect, it } from 'vitest'
import { buildListCommand } from './listViewCommand'

describe('buildListCommand', () => {
  it('maps the environment filter to its flag', () => {
    expect(
      buildListCommand({ cli: 'lrail', resource: 'apps', environment: 'prod' }),
    ).toBe('lrail apps list --environment prod')
  })
  it('quotes unsafe values and ignores flags a list lacks', () => {
    expect(
      buildListCommand({
        cli: 'lrail',
        resource: 'databases',
        environment: "a b'c",
      }),
    ).toBe("lrail databases list --environment 'a b'\\''c'")
    expect(
      buildListCommand({ cli: 'lrail', resource: 'domains', environment: 'x' }),
    ).toBe('lrail domains list')
  })
})
