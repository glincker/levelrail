// DEV only: account recovery status per scenario, with ?recovery=safe|off for the two extremes.
import type {
  RecoveryPath,
  RecoveryPathId,
  RecoveryStatus,
} from '../../queries/accountRecovery'
import type { ScenarioData } from './scenarios'

const HOST_COMMANDS = [
  {
    name: 'Reset the admin password',
    usage: 'sudo levelrail recover-admin --username admin',
  },
  {
    name: 'Reset two-factor',
    usage: 'sudo levelrail recover-admin --username admin --reset-2fa',
  },
]

function path(
  id: RecoveryPathId,
  scope: RecoveryPath['scope'],
  state: RecoveryPath['state'],
  fix?: RecoveryPath['fix'],
): RecoveryPath {
  return { id, scope, state, fix }
}

const SAFE: RecoveryPath[] = [
  path('email_delivery', 'instance', 'ok'),
  path('account_email_verified', 'account', 'ok'),
  path('login_code_enabled', 'account', 'ok'),
  path('mfa_recovery_codes', 'account', 'ok'),
  path('second_admin', 'instance', 'ok'),
  path('host_recovery_documented', 'instance', 'ok'),
]

function withPaths(patch: RecoveryPath[]): RecoveryPath[] {
  return SAFE.map((p) => patch.find((x) => x.id === p.id) ?? p)
}

const ROOT_EXTRAS = {
  delivery_verified_at: '2026-12-20T09:14:00Z',
  host_commands: HOST_COMMANDS,
}

export function recoveryFixture(
  data: ScenarioData,
  search: string,
): RecoveryStatus | null {
  const mode = new URLSearchParams(search).get('recovery')
  if (mode === 'off') return null
  const email = 'g***@example.com'
  if (mode === 'safe')
    return { level: 'safe', paths: SAFE, email, nudge: false, ...ROOT_EXTRAS }
  if (data.users[0]?.role === 'viewer') {
    return {
      level: 'at_risk',
      email,
      nudge: false,
      paths: withPaths([
        path(
          'mfa_recovery_codes',
          'account',
          'warn',
          'regenerate_recovery_codes',
        ),
      ]).filter((p) => p.scope === 'account'),
    }
  }
  if (data.apps.length === 0) {
    return {
      level: 'exposed',
      email: '',
      nudge: true,
      host_commands: HOST_COMMANDS,
      paths: withPaths([
        path('email_delivery', 'instance', 'missing', 'setup_email'),
        path(
          'account_email_verified',
          'account',
          'missing',
          'add_account_email',
        ),
        path('login_code_enabled', 'account', 'missing', 'enable_login_code'),
        path('second_admin', 'instance', 'missing', 'invite_second_admin'),
      ]),
    }
  }
  if (data.providers.some((p) => p.provider === 'scaleway' && p.has_token)) {
    return {
      level: 'at_risk',
      email,
      nudge: true,
      host_commands: HOST_COMMANDS,
      paths: withPaths([
        path('email_delivery', 'instance', 'missing', 'setup_email'),
        path('login_code_enabled', 'account', 'missing', 'enable_login_code'),
      ]),
    }
  }
  return {
    level: 'at_risk',
    email,
    nudge: true,
    ...ROOT_EXTRAS,
    paths: withPaths([
      path('email_delivery', 'instance', 'warn', 'send_test_email'),
      path(
        'mfa_recovery_codes',
        'account',
        'warn',
        'regenerate_recovery_codes',
      ),
    ]),
  }
}
