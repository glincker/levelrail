import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  ResetConfirmationError,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'

/** Turns on a switched-off cluster feature in place. Root only, and the server enforces it. */
export function EnableClusterSetting({
  setting,
}: Readonly<{ setting: string }>) {
  const { t } = useTranslation('clusters')
  const isRoot = useIsRoot()
  const save = useSetRuntimeSetting()
  if (!isRoot) return null
  if (save.isSuccess) {
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {t('enableSetting.done', { setting })}
      </p>
    )
  }
  const confirm = save.error instanceof ResetConfirmationError
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={save.isPending}
        onClick={() => {
          save.mutate({
            key: setting,
            value: true,
            confirmWeakening: confirm,
          })
        }}
      >
        {confirm ? t('enableSetting.confirm') : t('enableSetting.button')}
      </Button>
      {save.error ? (
        <p role="alert" className="text-xs text-destructive">
          {save.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 2043fd3fbd22
