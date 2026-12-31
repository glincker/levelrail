import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { toast } from '@/components/ui/toast'
import { useRestartApp } from '../../queries/apps'
import { useSecretFiles, useSetSecretDelivery } from '../../queries/secretFiles'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { HelpLink } from '../HelpLink'

interface Props {
  appName: string
  secretKey: string
}

// "Deliver as" for one secret or Vault variable. Works with names and paths
// only; the value is never requested.
export function SecretFileDelivery({ appName, secretKey }: Props) {
  const { t } = useTranslation('envEditor')
  const files = useSecretFiles(appName)
  const mutation = useSetSecretDelivery(appName)
  const restart = useRestartApp()
  const canEdit = useCanWriteSensitive()

  if (!files.data) return null
  const asFile = files.data.keys.includes(secretKey)
  const changed = mutation.isSuccess
  if (!canEdit && !asFile) return null

  return (
    <div className="space-y-1 text-xs text-muted-foreground">
      <div className="flex flex-wrap items-center gap-2">
        <span>{t('delivery.label')}</span>
        {canEdit ? (
          <SegmentedControl
            aria-label={`${t('delivery.label')} ${secretKey}`}
            value={asFile ? 'file' : 'env'}
            disabled={mutation.isPending}
            onValueChange={(next) => {
              restart.reset()
              mutation.mutate({ key: secretKey, file: next === 'file' })
            }}
            options={[
              { value: 'env', label: t('delivery.env') },
              { value: 'file', label: t('delivery.file') },
            ]}
          />
        ) : (
          <span className="font-medium text-foreground">
            {t('delivery.file')}
          </span>
        )}
      </div>
      {asFile ? (
        <>
          <p className="wrap-anywhere">
            {t('delivery.path')}{' '}
            <code className="font-mono text-foreground">
              {`${files.data.mount_dir}/${secretKey}`}
            </code>
          </p>
          <p className="wrap-anywhere">
            {t('delivery.variable', { variable: `${secretKey}_FILE` })}
          </p>
          <p>{t('delivery.nextDeployFile', { key: secretKey })}</p>
          <p>{t('delivery.requirements')}</p>
          <HelpLink
            variant="inline"
            className="text-xs"
            path="/environment-and-secrets#secrets-delivered-as-files"
            label={t('delivery.docs')}
          />
        </>
      ) : null}
      {changed && !asFile ? (
        <p role="status">{t('delivery.nextDeployEnv', { key: secretKey })}</p>
      ) : null}
      {mutation.error ? (
        <p role="alert" className="text-destructive">
          {mutation.error.message}
        </p>
      ) : null}
      {changed && canEdit ? (
        <>
          <Button
            type="button"
            size="sm"
            variant="outline"
            writeAction
            disabled={restart.isPending}
            onClick={() => {
              restart.mutate(appName, {
                onSuccess: () => {
                  mutation.reset()
                  toast.add({
                    title: t('redeploy.restarting', { name: appName }),
                    type: 'success',
                  })
                },
              })
            }}
          >
            {t('redeploy.restart')}
          </Button>
          {restart.error ? (
            <p role="alert" className="text-destructive">
              {restart.error.message}
            </p>
          ) : null}
        </>
      ) : null}
    </div>
  )
}

// ref: 32f3dd9fcb78
