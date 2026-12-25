import type { DoctorCheck } from '../../queries/systemDoctor'

/** What a first app depends on; shown before the rest of the report. */
const ESSENTIAL = [
  'docker',
  'docker_version',
  'disk_space',
  'ram',
  'cpu',
  'port_http',
  'port_https',
  'firewall',
  'dns_domains',
  'reachability',
  'database',
  'data_dir_writable',
]

export const checkId = (check: DoctorCheck) => check.check_id ?? check.code

function rank(check: DoctorCheck): number {
  const essential = ESSENTIAL.indexOf(checkId(check))
  const place = essential < 0 ? ESSENTIAL.length : essential
  // A check that could not run says less than any that did.
  return check.status === 'unknown' ? place + ESSENTIAL.length + 1 : place
}

/** splitChecks separates what needs a look, failures first, from the rest in order of importance. */
export function splitChecks(checks: readonly DoctorCheck[]): {
  problems: DoctorCheck[]
  rest: DoctorCheck[]
} {
  const fails = checks.filter((c) => c.status === 'fail')
  const warns = checks.filter((c) => c.status === 'warn')
  return {
    problems: [...fails, ...warns],
    rest: checks
      .filter((c) => c.status === 'ok' || c.status === 'unknown')
      .sort((a, b) => rank(a) - rank(b)),
  }
}

// ref: c416d0a99a59
