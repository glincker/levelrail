import { describe, expect, it } from 'vitest'
import { normalizeImageInput } from './imageInput'

describe('normalizeImageInput', () => {
  it.each([
    ['docker pull nginx:1.27', 'nginx:1.27'],
    ['$ docker pull --platform linux/arm64 ghcr.io/o/a:v1', 'ghcr.io/o/a:v1'],
    ['docker image pull --platform=linux/amd64 -q redis', 'redis'],
    ['https://hub.docker.com/_/nginx', 'nginx'],
    ['hub.docker.com/r/org/name/tags?name=1', 'org/name'],
  ])('reads %s', (input, want) => {
    expect(normalizeImageInput(input)).toBe(want)
  })

  it.each([
    'nginx:1.27',
    'r/org/name',
    'registry.example.com/r/app@sha256:abc',
    'docker pull',
  ])('leaves %s alone', (input) => {
    expect(normalizeImageInput(input)).toBe(input)
  })
})
