/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const HERE = dirname(fileURLToPath(import.meta.url))
const CLI = join(HERE, '../../../cmd/levelrail-cli')
const read = (path: string) => readFileSync(path, 'utf8')

// Which Go files declare the flags of each builder.
const SOURCES: Record<string, string[]> = {
  createAppCommand: ['apps_create.go'],
  createGitAppCommand: ['apps_create.go'],
  createDatabaseCommand: ['databases_create.go'],
  cloneAppCommand: ['apps_clone.go'],
  eventWebhookCommand: ['event_webhooks.go'],
  monitorCommand: ['monitors.go'],
  scheduledTaskCommand: ['apps_scheduled_tasks.go'],
  alertRuleCommand: ['apps_alerts.go'],
  backupScheduleCommand: ['backups_schedule.go'],
}
// Helpers whose flags belong to the app builders.
const APP_HELPERS = ['envFlags', 'healthFlags', 'sharedAppFlags']

function body(source: string, name: string): string {
  const start = source.indexOf(`function ${name}(`)
  const end = source.indexOf('\n}\n', start)
  return start < 0 ? '' : source.slice(start, end)
}

// A flag is declared by name in quotes, or built as which+"-path".
function declared(go: string, flag: string): boolean {
  const name = flag.slice(2)
  if (go.includes(`"${name}"`)) return true
  return /^(readiness|liveness)-/.test(name)
    ? go.includes(`"${name.slice(name.indexOf('-'))}"`)
    : false
}

describe('create command flags exist in the CLI', () => {
  const builders = read(join(HERE, 'createCommands.ts'))
  // Descriptor driven commands declare some flags from the shared registry.
  const registry = read(
    join(HERE, '../../../internal/fielddesc/event_webhook.go'),
  )

  it.each(Object.entries(SOURCES))('%s', (builder, files) => {
    let code = body(builders, builder)
    if (builder.startsWith('create') && builder.includes('App'))
      code += APP_HELPERS.map((h) => body(builders, h)).join('\n')
    const flags = [...code.matchAll(/'(--[a-z][a-z-]*)'/g)]
      .map((m) => m[1] ?? '')
      .filter((f) => f !== '--')
    expect(flags.length).toBeGreaterThan(0)

    let go = files.map((f) => read(join(CLI, f))).join('\n')
    if (builder === 'eventWebhookCommand') go += registry
    expect(flags.filter((f) => !declared(go, f))).toEqual([])
  })

  // Built from the probe name, so the scan above cannot see them.
  it('health probe flags', () => {
    const go = read(join(CLI, 'apps_create.go'))
    for (const suffix of ['path', 'interval', 'timeout'])
      expect(go).toContain(`"-${suffix}"`)
  })
})
