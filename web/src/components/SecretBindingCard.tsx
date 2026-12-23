import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { HelpLink } from '@/components/HelpLink'
import { toast } from '@/components/ui/toast'
import { SettingRow } from './settingsKit/SettingRow'
import { useRebindSecrets, useSecretBinding } from '../queries/secretBinding'

export function SecretBindingCard() {
  const { t } = useTranslation('settingsSections')
  const { data: status, isLoading } = useSecretBinding()
  const rebind = useRebindSecrets()

  if (isLoading || !status) {
    return null
  }

  const failures = rebind.data?.failed ?? []

  function bind() {
    rebind.mutate(undefined, {
      onSuccess: (result) => {
        toast.add({
          title: t(
            result.failedCount > 0
              ? 'general.sections.secrets.boundPartial'
              : 'general.sections.secrets.bound',
            { rebound: result.rebound, failed: result.failedCount },
          ),
          type: result.failedCount > 0 ? 'error' : 'success',
        })
      },
      onError: (err) => {
        toast.add({ title: err.message, type: 'error' })
      },
    })
  }

  return (
    <SettingRow
      label={
        <span className="inline-flex items-center gap-1.5">
          {t('general.sections.secrets.binding')}
          <HelpLink
            path="/master-key-rotation#binding-secrets-to-their-slot"
            label={t('general.sections.secrets.binding')}
          />
        </span>
      }
      hint={t('general.sections.secrets.bindingHint')}
      status={
        <>
          {status.legacy > 0 ? (
            <Badge variant="warning">
              {t('general.sections.secrets.legacy', { total: status.legacy })}
            </Badge>
          ) : (
            <Badge variant="success">
              {t('general.sections.secrets.allBound')}
            </Badge>
          )}
          <span className="text-xs text-muted-foreground">
            {t('general.sections.secrets.boundOf', {
              bound: status.bound,
              total: status.total,
            })}
          </span>
        </>
      }
      control={
        status.legacy > 0 ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={rebind.isPending}
            onClick={bind}
          >
            {rebind.isPending
              ? t('general.sections.secrets.binding_busy')
              : t('general.sections.secrets.bindNow')}
          </Button>
        ) : undefined
      }
    >
      {failures.length > 0 ? (
        <ul className="space-y-1 text-xs text-muted-foreground">
          {failures.map((f) => (
            <li key={`${f.owner}/${f.key}`} className="break-all font-mono">
              {f.owner}/{f.key}: {f.reason}
            </li>
          ))}
        </ul>
      ) : null}
    </SettingRow>
  )
}
