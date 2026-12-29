import { describe, expect, it } from 'vitest'
import { firstLoadRequests } from './first-load-requests.mjs'

describe('firstLoadRequests', () => {
  it('counts each blocking same-origin file once', () => {
    const html = `
      <!-- <script src="/commented.js"></script> -->
      <script src="/theme-init.js"></script>
      <link rel="icon" href="/favicon.ico" />
      <link rel="manifest" href="/manifest.webmanifest" />
      <link
        rel="preload"
        href="/fonts/a.woff2"
        as="font"
      />
      <script type="module" crossorigin src="/assets/index-a.js"></script>
      <link rel="modulepreload" crossorigin href="/assets/react-a.js">
      <link rel="modulepreload" href="/assets/react-a.js">
      <link rel="stylesheet" href="/assets/shell-a.css">
      <script src="https://example.com/x.js"></script>`
    expect(firstLoadRequests(html)).toEqual([
      '/theme-init.js',
      '/fonts/a.woff2',
      '/assets/index-a.js',
      '/assets/react-a.js',
      '/assets/shell-a.css',
    ])
  })
})
