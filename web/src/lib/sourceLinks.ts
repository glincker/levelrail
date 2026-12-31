// Links a stack frame to its source at the deployed commit. Anything unsure returns
// null so the frame stays plain text. Only host and path of the repository URL are
// used, so credentials in it never reach a link.

import { gitHostname } from './gitHost'
import type { ErrorFrame } from '../types/errorTracking'

export interface SourceRepo {
  repoUrl: string
  provider?: string
  baseDirectory?: string
  commit: string
}

type Forge = 'github' | 'gitlab' | 'bitbucket'

const COMMIT = /^[0-9a-f]{7,64}$/i
const SOURCE_FILE =
  /\.(c|cc|cpp|cs|cjs|cts|ex|exs|go|java|js|jsx|kt|mjs|mts|php|py|rb|rs|scala|svelte|swift|ts|tsx|vue)$/i
const VENDORED = /(^|\/)(node_modules|site-packages|dist-packages|vendor)\//

function forgeOf(host: string, provider?: string): Forge | null {
  if (host === 'github.com') return 'github'
  if (host === 'gitlab.com' || provider === 'gitlab') return 'gitlab'
  if (host === 'bitbucket.org') return 'bitbucket'
  return null
}

function repoBase(repoUrl: string): { host: string; base: string } | null {
  const value = repoUrl.trim()
  const host = gitHostname(value)
  if (!host) return null
  const scp = /^[\w.-]+@[\w.-]+:(?!\/)(.+)$/.exec(value)?.[1]
  let authority = host
  let path = scp ?? ''
  if (!scp) {
    try {
      const url = new URL(
        /^[a-z][a-z0-9+.-]*:\/\//i.test(value) ? value : `https://${value}`,
      )
      // An ssh port is not the web port.
      authority = url.protocol.startsWith('http') ? url.host : url.hostname
      path = url.pathname
    } catch {
      return null
    }
  }
  path = path.replace(/^\/+|\/+$/g, '').replace(/\.git$/, '')
  if (!path.includes('/') || /[@?#]/.test(path)) return null
  return { host, base: `https://${authority}/${path}` }
}

// /app is the working directory of the images built here.
function repoPath(frame: ErrorFrame, baseDirectory?: string): string | null {
  const raw = frame.filename ?? frame.abs_path
  if (!raw || frame.in_app === false) return null
  const path = raw.replace(/^(app:\/\/\/|\/app\/|\.\/)/, '')
  if (
    path.startsWith('/') ||
    /[:\\<>?#]/.test(path) ||
    path.split('/').some((s) => s === '..' || s === '') ||
    VENDORED.test(path) ||
    !SOURCE_FILE.test(path)
  )
    return null
  const root = (baseDirectory ?? '').replace(/^(\.\/|\/)+|\/+$/g, '')
  if (!root || root === '.' || path.startsWith(`${root}/`)) return path
  return `${root}/${path}`
}

export function sourceLink(repo: SourceRepo, frame: ErrorFrame): string | null {
  if (!COMMIT.test(repo.commit)) return null
  const location = repoBase(repo.repoUrl)
  if (!location) return null
  const forge = forgeOf(location.host, repo.provider)
  const path = repoPath(frame, repo.baseDirectory)
  if (!forge || !path) return null
  const file = path.split('/').map(encodeURIComponent).join('/')
  const line = frame.lineno ? String(frame.lineno) : ''
  const { base } = location
  switch (forge) {
    case 'github':
      return `${base}/blob/${repo.commit}/${file}${line && `#L${line}`}`
    case 'gitlab':
      return `${base}/-/blob/${repo.commit}/${file}${line && `#L${line}`}`
    case 'bitbucket':
      return `${base}/src/${repo.commit}/${file}${line && `#lines-${line}`}`
  }
}

// ref: 669014948cfa
