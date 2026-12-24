import { expect, it } from 'vitest'
import config from '../vite.config.js'

it('forwards WebSockets to the API, so terminals work on the dev server', () => {
  expect(config.server?.proxy?.['/api']).toMatchObject({ ws: true })
})
