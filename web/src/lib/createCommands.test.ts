import { describe, expect, it } from 'vitest'
import {
  alertRuleCommand,
  backupScheduleCommand,
  createAppCommand,
  createDatabaseCommand,
  createGitAppCommand,
  eventWebhookCommand,
  monitorCommand,
  scheduledTaskCommand,
  jobRequestCommand,
} from './createCommands'

describe('create form commands', () => {
  it('never prints a secret or plain env value', () => {
    const out = createAppCommand('lrail', {
      name: 'shop',
      image: 'nginx:1.27',
      port: 80,
      env: { MODE: 'plain-value' },
      secrets: { API_KEY: 'sk-live-123' },
    })
    expect(out.command).toBe(
      'lrail apps create --name shop --image nginx:1.27 --port 80 --secret API_KEY="$API_KEY"',
    )
    expect(out.notes).toEqual([{ key: 'env', detail: 'MODE' }])
  })

  it('never puts note text in the command', () => {
    const hostile = 'x\n# $(rm -rf /)'
    const out = createAppCommand(
      'lrail',
      { name: "a'; rm -rf /", image: 'x', port: 1, env: { [hostile]: 'v' } },
      { notes: [{ key: 'field', detail: hostile }] },
    )
    expect(out.command).toContain("--name 'a'\\''; rm -rf /'")
    expect(out.command).not.toContain('$(')
    expect(out.command).not.toContain('#')
  })

  it('refuses to invent a static build', () => {
    expect(
      createGitAppCommand(
        'lrail',
        { name: 'site', image: 'x', port: 80 },
        {
          repoUrl: 'https://example.com/r.git',
          ref: 'main',
          buildType: 'static',
        },
      ),
    ).toEqual({
      command: null,
      notes: [{ key: 'buildType', detail: 'static' }],
    })
  })

  it('keeps one domain, asks for https and names what is left', () => {
    const out = createAppCommand(
      'lrail',
      {
        name: 'shop',
        image: 'x',
        port: 80,
        host_port: 8080,
        domains: ['a.example.com', 'b.example.com'],
        resources: { memory_bytes: 1 },
      },
      { https: true },
    )
    expect(out.command).toContain(
      '--host-port 8080 --domain a.example.com --https',
    )
    expect(out.command).not.toContain('b.example.com')
    expect(out.notes).toEqual([
      { key: 'domains', detail: 'b.example.com' },
      { key: 'resources' },
    ])
  })

  it('hides addresses that can carry a token', () => {
    const hook = eventWebhookCommand('lrail', {
      name: 'h',
      url: 'https://hooks.example.com/T0/secret',
    })
    expect(hook.command).toContain('--url "$WEBHOOK_URL"')
    const git = createGitAppCommand(
      'lrail',
      { name: 'api', image: 'x', port: 80 },
      {
        repoUrl: 'https://example.com/r.git',
        ref: 'main',
        buildType: 'dockerfile',
        buildArgs: { '1Key': 'tok' },
      },
    )
    expect(git.command).not.toContain('tok')
    expect(git.command).toContain('"$_1KEY"')
  })

  it('hides a password inside a repository URL', () => {
    const out = createGitAppCommand(
      'lrail',
      { name: 'api', image: 'x', port: 80 },
      {
        repoUrl: 'https://u:tok@example.com/r.git',
        ref: 'main',
        buildType: 'railpack',
      },
    )
    expect(out.command).not.toContain('tok')
    expect(out.command).toContain('--repo "$REPO_URL"')
  })

  it('builds database, monitor, job, alert and backup commands', () => {
    expect(
      createDatabaseCommand('lrail', {
        name: 'db',
        engine: 'postgres',
        version: '17',
        backup: { schedule: '0 3 * * *', targetId: 't1' },
      }).command,
    ).toBe(
      "lrail databases create --name db --engine postgres --version 17 --backup-schedule '0 3 * * *' --backup-target t1",
    )
    expect(
      scheduledTaskCommand('lrail', {
        app: 'shop',
        argv: ['echo', 'a b'],
        schedule: '0 3 * * *',
      }).command,
    ).toBe(
      "lrail apps scheduled-tasks create shop --schedule '0 3 * * *' -- echo 'a b'",
    )
    expect(
      alertRuleCommand('lrail', {
        app: 'shop',
        name: 'hook',
        kind: 'crashloop',
        notifyUrl: 'https://hooks.example.com/secret',
      }).command,
    ).not.toContain('hooks.example.com')
    expect(
      backupScheduleCommand('lrail', {
        database: 'db',
        targetId: 't1',
        cron: '0 3 * * *',
        retain: 7,
      }).command,
    ).toBe(
      "lrail backups schedule set db --target t1 --cron '0 3 * * *' --retain 7",
    )
  })
})

describe('jobRequestCommand', () => {
  const req = {
    command: ['echo', 'hi'],
    schedule: '0 3 * * *',
    enabled: true,
    timezone: 'UTC',
    catch_up: 'skip' as const,
  }

  it('says nothing about defaults', () => {
    expect(jobRequestCommand('lrail', 'shop', req).notes).toEqual([])
  })

  it('names what the command cannot carry', () => {
    const out = jobRequestCommand('lrail', 'shop', {
      ...req,
      name: 'nightly',
      catch_up: 'run_once',
    })
    expect(out.notes).toEqual([{ key: 'catchUp' }, { key: 'name' }])
  })
})

describe('monitorCommand', () => {
  const base = { interval_seconds: 60, timeout_ms: 5000 }
  const command = (input: Parameters<typeof monitorCommand>[1]) =>
    monitorCommand('lrail', input).command

  it('writes an http check with its places and status link', () => {
    expect(
      command({
        ...base,
        name: 'web',
        kind: 'http',
        url: 'https://example.com',
        status_link: true,
        locations: ['cp', 'n1'],
      }),
    ).toBe(
      'lrail monitors create --name web --kind http --url https://example.com --interval 60s --timeout 5000ms --location cp --location n1 --status-link',
    )
  })

  it('writes certificate days', () => {
    expect(
      command({
        ...base,
        name: 'cert',
        kind: 'tls',
        host: 'example.com',
        port: 443,
        warn_days: 30,
        crit_days: 7,
      }),
    ).toContain('--warn-days 30 --crit-days 7')
  })

  it('writes heartbeat grace and no timeout', () => {
    const out = command({
      ...base,
      name: 'cron',
      kind: 'heartbeat',
      grace_seconds: 120,
      sdk_check_ins: true,
    })
    expect(out).toContain('--grace 120s --sdk-check-ins')
    expect(out).not.toContain('--timeout')
  })

  it('hides an address with a query string, also as the name', () => {
    const url = 'https://example.com/?key=tok'
    const out = monitorCommand('lrail', {
      ...base,
      name: url,
      kind: 'http',
      url,
    })
    expect(out.command).not.toContain('tok')
    expect(out.command).toContain('--url "$MONITOR_URL"')
    expect(out.notes).toEqual([{ key: 'setVariable', detail: 'MONITOR_URL' }])
  })
})
