import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { RuntimeBadges } from './RuntimeBadges'
import type { DoctorCheck } from '../queries/systemDoctor'
import { CtaHelpLink, CtaText } from './CtaText'

export interface CheckCta {
  message: ReactNode
  action: ReactNode
}

const inlineLinkClassName =
  'inline-flex items-center gap-1 text-sm text-primary underline underline-offset-4 hover:no-underline'

// Checks whose server text is only a command: each links to the page that fixes it.
const PAGE_CTAS = {
  notify_reachable: { to: '/settings/notification-channels', id: 'channels' },
  token_hygiene: { to: '/settings/tokens', id: 'tokens' },
  tokens_hygiene: { to: '/settings/tokens', id: 'tokens' },
  update_available: { to: '/settings/updates', id: 'updates' },
} as const

function pageCta(check: DoctorCheck): CheckCta | null {
  if (check.status !== 'warn' || !Object.hasOwn(PAGE_CTAS, check.code)) {
    return null
  }
  const { to, id } = PAGE_CTAS[check.code as keyof typeof PAGE_CTAS]
  return {
    message: <CtaText id={`${id}.message`} />,
    action: (
      <Link to={to} className={inlineLinkClassName}>
        <CtaText id={`${id}.action`} />
      </Link>
    ),
  }
}

function helpCta(id: string, path: string): CheckCta {
  return {
    message: <CtaText id={`${id}.message`} />,
    action: <CtaHelpLink path={path} id={`${id}.action`} />,
  }
}

// PORT_CHECK_CODE matches port_<n> for whatever ports this instance's
// ingress is actually configured on (APP_INGRESS_HTTP_ADDR/
// APP_INGRESS_HTTPS_ADDR), not just the literal port_80/port_443 codes
// a default-port instance reports.
const PORT_CHECK_CODE = /^port_\d+$/
// REGISTRY_REACHABILITY_CODE matches registry_reachability_<host>, the
// same "handle generically for any configured host" shape PORT_CHECK_CODE
// already establishes for port_<n>.
const REGISTRY_REACHABILITY_CODE = /^registry_reachability_/

// One CTA per failure mode that actually has a useful next step, keyed by
// doctorCheckResource.code (internal/api/doctor.go) and status. Checks
// with no genuinely actionable next step beyond "fix your host" (the
// database ping, a port check that only failed because it needs elevated
// privileges to probe) are deliberately left without a CTA rather than
// padded out with a link to nothing.
export function getCheckCta(check: DoctorCheck): CheckCta | null {
  // Handle port checks generically for any configured port, not just 80/443
  if (PORT_CHECK_CODE.test(check.code)) {
    return check.status === 'fail'
      ? helpCta('port', '/troubleshooting#port-80-or-443-is-already-in-use')
      : null
  }

  // Handle registry checks generically for any configured host, not just
  // the Docker Hub default.
  if (REGISTRY_REACHABILITY_CODE.test(check.code)) {
    return check.status === 'warn'
      ? helpCta('registry', '/troubleshooting#registry-reachability-failed')
      : null
  }

  switch (check.code) {
    case 'agent_advertise_reachability':
      return check.status === 'fail' || check.status === 'warn'
        ? helpCta(
            'agentAdvertise',
            '/troubleshooting#agent-advertise-host-is-unreachable',
          )
        : null

    case 'disk_io_latency':
      return check.status === 'warn'
        ? helpCta('diskLatency', '/troubleshooting#disk-write-latency-is-high')
        : null

    case 'docker':
      return check.status === 'fail'
        ? helpCta(
            'docker',
            '/troubleshooting#docker-permission-denied-when-the-control-plane-starts',
          )
        : null

    case 'disk_space':
      if (check.status === 'warn') {
        return {
          message: <CtaText id="diskSpace.message" />,
          action: (
            <Link
              to="/settings/cleanup"
              search={{ tab: 'disk' }}
              className={inlineLinkClassName}
            >
              <CtaText id="diskSpace.action" />
            </Link>
          ),
        }
      }
      return null

    case 'data_dir_writable':
      return check.status === 'fail'
        ? helpCta(
            'dataDir',
            '/troubleshooting#the-data-directory-isn-t-writable',
          )
        : null

    case 'master_key_rotation':
      return check.status === 'warn'
        ? helpCta('keyRotation', '/master-key-rotation#how-to-rotate')
        : null

    case 'secret_binding':
      return check.status === 'warn'
        ? helpCta(
            'secretBinding',
            '/master-key-rotation#binding-secrets-to-their-slot',
          )
        : null

    case 'git_connections':
      if (check.status === 'warn') {
        return {
          message: <CtaText id="gitConnections.message" />,
          action: (
            <Link
              to="/settings/git-connections"
              className={inlineLinkClassName}
            >
              <CtaText id="gitConnections.action" />
            </Link>
          ),
        }
      }
      return null

    case 'stale_secrets':
      if (check.status === 'warn') {
        return {
          message: <CtaText id="staleSecrets.message" />,
          action: (
            <Link to="/projects" className={inlineLinkClassName}>
              <CtaText id="staleSecrets.action" />
            </Link>
          ),
        }
      }
      return null

    case 'container_runtime':
      if (check.status !== 'warn' && !check.engine_kind) return null
      return {
        message: (
          <CtaText
            id={
              check.status === 'warn'
                ? 'runtimeBestEffort.message'
                : 'runtimeSupported.message'
            }
          />
        ),
        action: (
          <RuntimeBadges kind={check.engine_kind} level={check.support_level} />
        ),
      }

    case 'firewall':
      if (check.status === 'warn' || check.status === 'unknown') {
        return {
          message: (
            <CtaText
              id={
                check.status === 'warn'
                  ? 'firewall.open'
                  : 'firewall.undetermined'
              }
            />
          ),
          action: (
            <CtaHelpLink
              path="/security#fresh-box-hardening-checklist"
              id="firewall.action"
            />
          ),
        }
      }
      return null

    default:
      return pageCta(check)
  }
}
