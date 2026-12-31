import type { AttentionItem } from './attention'
import type { NodeResource } from '../types/nodeDetail'
import type { NodeCertRenewal, NodeCertResource } from '../types/nodeCert'
import { translateShared } from './activeLocale'

function renewalSuffix(r?: NodeCertRenewal): string {
  if (!r?.last_error) return ''
  const retry = r.next_retry_at
    ? translateShared(
        'attentionList:nodeAgent.nextRetry',
        '. Next retry {{at}}',
        { at: r.next_retry_at },
      )
    : ''
  return `${translateShared('attentionList:nodeAgent.lastError', '. Last error: {{error}}', { error: r.last_error })}${retry}`
}

// Lower-case form of nodeCertLabel for the expiring states.
function certStatus(cert: NodeCertResource): string {
  if (cert.state === 'unknown')
    return translateShared(
      'attentionList:nodeAgent.certExpiryUnknown',
      'cert expiry unknown',
    )
  const days = cert.days_remaining ?? 0
  if (days < 1)
    return translateShared(
      'attentionList:nodeAgent.certExpiresToday',
      'cert expires today',
    )
  return translateShared(
    'attentionList:nodeAgent.certExpiresIn',
    'cert expires in {{count}} days',
    { count: days, defaultValue_one: 'cert expires in {{count}} day' },
  )
}

// Mirrors internal/attention's nodeAgentItems: failing certificate
// renewal, expired or revoked certificates, and outdated agents.
export function nodeAgentAttentionItems(node: NodeResource): AttentionItem[] {
  const items: AttentionItem[] = []
  const target = { kind: 'node' as const, id: node.id }
  const cert = node.cert
  const reenroll = cert?.key_origin === 'reenroll_required'
  if (cert && !(reenroll && cert.state !== 'revoked')) {
    switch (cert.state) {
      case 'expired':
        items.push({
          id: `node-cert:${node.id}`,
          severity: 'critical',
          title: translateShared(
            'attentionList:nodeAgent.agentCertExpired',
            'Node {{name}}: agent certificate expired',
            { name: node.name },
          ),
          detail: translateShared(
            'attentionList:nodeAgent.reenrollDetail',
            'Re-enroll the node from its detail page',
          ),
          target,
        })
        break
      case 'critical':
      case 'expiring':
        items.push({
          id: `node-cert:${node.id}`,
          severity: cert.state === 'critical' ? 'critical' : 'warning',
          title: translateShared(
            'attentionList:nodeAgent.nodeTitle',
            'Node {{name}}: {{status}}',
            {
              name: node.name,
              status: certStatus(cert),
            },
          ),
          detail: `${translateShared('attentionList:nodeAgent.renewalFailing', 'Certificate renewal is not succeeding')}${renewalSuffix(cert.renewal)}`,
          target,
        })
        break
      case 'revoked':
        items.push({
          id: `node-cert:${node.id}`,
          severity: 'warning',
          title: translateShared(
            'attentionList:nodeAgent.agentCertRevoked',
            'Node {{name}}: agent certificate revoked',
            { name: node.name },
          ),
          detail: translateShared(
            'attentionList:nodeAgent.reenrollOrDelete',
            'Re-enroll or delete the node',
          ),
          target,
        })
        break
    }
  }
  if (node.agent?.outdated) {
    items.push({
      id: `node-agent:${node.id}`,
      severity: 'warning',
      title: translateShared(
        'attentionList:nodeAgent.agentOutdated',
        'Node {{name}}: agent is outdated',
        { name: node.name },
      ),
      detail: translateShared(
        'attentionList:nodeAgent.agentOutdatedDetail',
        'Agent {{version}} is older than the minimum {{min}}',
        {
          version:
            node.agent.version ||
            translateShared(
              'attentionList:nodeAgent.versionUnknown',
              'version unknown',
            ),
          min: node.agent.min_version ?? '',
        },
      ),
      target,
      class: 'recommendation',
    })
  }
  return items
}
