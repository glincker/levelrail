import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { useRevokeToken } from '../queries/tokens'
import { ABILITY_LABEL_KEY, type TokenResource } from '../types/token'
import { formatDateTime } from '@/lib/formatDate'

export function RevokeTokenDialog({
  token,
  renderTrigger,
}: {
  token: TokenResource
  /** Replaces the default Revoke button, e.g. with a row menu that calls open. */
  renderTrigger?: (open: () => void) => ReactNode
}) {
  const { t } = useTranslation('common')
  const { t: te } = useTranslation('tokenExpiry')
  const revokeToken = useRevokeToken()
  const usedAt = token.last_used_at
    ? formatDateTime(new Date(token.last_used_at))
    : null

  const consequences: [string, ...string[]] = [
    t('confirmAction.token.consequence0', {
      defaultValue: 'Anything using this token loses access immediately.',
    }),
    t('confirmAction.token.consequence1', {
      defaultValue: 'This cannot be undone.',
    }),
    // Recorded use is the only evidence of what would break.
    usedAt === null
      ? te('revoke.neverUsed')
      : token.last_ip
        ? te('revoke.lastUsedFrom', { time: usedAt, ip: token.last_ip })
        : te('revoke.lastUsed', { time: usedAt }),
  ]
  if (token.abilities.length > 0) {
    consequences.push(
      t('confirmAction.token.abilities', {
        defaultValue: 'Abilities: {{abilities}}',
        abilities: token.abilities
          .map((a) =>
            te(`ability.${ABILITY_LABEL_KEY[a]}`, { defaultValue: a }),
          )
          .join(', '),
      }),
    )
  }

  if (token.dev_fixture) {
    consequences.push(
      t('confirmAction.token.devFixture', {
        defaultValue:
          'Dev fixture tokens are reseeded on the next dev-mode start unless you remove them from the fixtures file.',
      }),
    )
  }

  return (
    <ConfirmAction
      trigger={(openDialog) =>
        renderTrigger ? (
          renderTrigger(openDialog)
        ) : (
          <Button variant="destructive" size="sm" onClick={openDialog}>
            {t('confirmAction.token.trigger', { defaultValue: 'Revoke' })}
          </Button>
        )
      }
      title={t('confirmAction.token.title', {
        defaultValue: 'Revoke "{{name}}"?',
        name: token.name,
      })}
      consequences={consequences}
      confirmLabel={t('confirmAction.token.confirm', {
        defaultValue: 'Revoke token',
      })}
      pendingLabel={t('confirmAction.token.pending', {
        defaultValue: 'Revoking...',
      })}
      pending={revokeToken.isPending}
      error={revokeToken.isError ? revokeToken.error.message : null}
      onOpenChange={(next) => {
        if (!next) revokeToken.reset()
      }}
      onConfirm={(close) => {
        revokeToken.mutate(token.id, {
          onSuccess: () => {
            close()
            toast.add({
              title: t('confirmAction.token.success', {
                defaultValue: 'Token "{{name}}" revoked.',
                name: token.name,
              }),
              type: 'success',
            })
          },
        })
      }}
    />
  )
}
