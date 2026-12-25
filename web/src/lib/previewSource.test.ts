import { describe, expect, it } from 'vitest'
import type { AppGroup } from '../types/appGroup'
import type { GitSourceResource } from '../types/gitSource'
import {
  imagePreviewShape,
  previewTargetOf,
  splitSecretFiles,
} from './previewSource'

function group(appId: string | undefined, names: string[]): AppGroup {
  return {
    app_id: appId,
    services: names.map((name) => ({ name })),
  } as unknown as AppGroup
}

function source(fields: Partial<GitSourceResource>): GitSourceResource {
  return fields as GitSourceResource
}

describe('splitSecretFiles', () => {
  it('leaves env, key and credential files out, in any folder and case', () => {
    const secret = [
      '.env',
      'api/.env.production',
      'prod.env',
      'certs/server.PEM',
      'id_ed25519',
      '.aws/config',
      'home/.ssh/known_hosts',
      'infra/terraform.tfstate.backup',
      '.npmrc',
    ]
    const plain = ['Dockerfile', 'src/environment.ts', 'docs/keys.md']
    const { kept, left } = splitSecretFiles(
      [...secret, ...plain].map((path) => ({ path, file: new File([], path) })),
    )
    expect(left.map((f) => f.path)).toEqual(secret)
    expect(kept.map((f) => f.path)).toEqual(plain)
  })
})

describe('previewTargetOf', () => {
  it.each([
    ['a service of a group', 'shop-web', group('shop', ['shop-web']), 'shop'],
    ['an app with no group', 'web', group(undefined, ['web']), 'web'],
    ['no group loaded yet', 'web', undefined, 'web'],
    [
      'a group with a service of its own name',
      'shop-api',
      group('shop', ['shop', 'shop-api']),
      'shop-api',
    ],
    [
      'a group that holds an unrelated app',
      'shop-web',
      group('shop', ['shop-web', 'blog']),
      'shop-web',
    ],
  ])('previews the right app for %s', (_, name, g, want) => {
    expect(previewTargetOf(name, g)).toBe(want)
  })
})

describe('imagePreviewShape', () => {
  it('asks for an image of every built service that previews include', () => {
    const shape = imagePreviewShape(
      source({
        services: {
          web: { build: { type: 'dockerfile' } },
          api: { build: { type: 'dockerfile' } },
          cache: { build: { type: 'image' } },
          docs: { build: { type: 'dockerfile' } },
        },
      }),
      ['docs'],
    )
    expect(shape).toEqual({ kind: 'services', required: ['api', 'web'] })
  })

  it('tells compose, static and one service apps apart', () => {
    expect(imagePreviewShape(source({ compose_path: 'compose.yml' }))).toEqual({
      kind: 'compose',
    })
    expect(imagePreviewShape(source({ build_type: 'static' }))).toEqual({
      kind: 'static',
    })
    expect(imagePreviewShape(source({ build_type: 'dockerfile' }))).toEqual({
      kind: 'single',
    })
  })
})
