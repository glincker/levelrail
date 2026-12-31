import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { applyEnv, EnvLockedSecretError } from '../../queries/envApply'
import { appKeys } from '../../queries/apps'
import { secretKeys } from '../../queries/secrets'
import { useEnvWarningToast } from '../../hooks/useEnvWarningToast'

/** Renames one variable; the value stays on the server and is never shown. */
export default function RenameVariableDialog({
  app,
  name,
  onClose,
}: {
  app: string
  name: string
  onClose: () => void
}) {
  const { t } = useTranslation('envEditor')
  const inputId = useId()
  const [next, setNext] = useState(name)
  const target = next.trim()
  const queryClient = useQueryClient()
  const showWarnings = useEnvWarningToast()
  const rename = useMutation({
    meta: { errorToast: false },
    mutationFn: (overwriteLocked: boolean) =>
      applyEnv(app, {
        rename: { [name]: target },
        ...(overwriteLocked ? { overwrite_locked: true } : {}),
      }),
    onSuccess: (result) => {
      showWarnings(result.warnings)
      void queryClient.invalidateQueries({ queryKey: appKeys.detail(app) })
      void queryClient.invalidateQueries({ queryKey: secretKeys.list(app) })
      toast.add({
        title: t('rename.done', { from: name, to: target }),
        type: 'success',
      })
      onClose()
    },
  })
  const locked = rename.error instanceof EnvLockedSecretError
  const message = locked ? t('rename.locked') : rename.error?.message

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('rename.title', { key: name })}
      subtitle={t('rename.description')}
      focusBody
    >
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault()
          rename.mutate(locked)
        }}
      >
        <Field>
          <FieldLabel htmlFor={inputId}>{t('rename.label')}</FieldLabel>
          <Input
            id={inputId}
            value={next}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            className="font-mono"
            aria-invalid={message ? true : undefined}
            onChange={(event) => {
              setNext(event.target.value)
              rename.reset()
            }}
          />
          <FieldError errors={message ? [{ message }] : []} />
        </Field>
        <p className="text-sm text-muted-foreground">
          {t('rename.consequence')}
        </p>
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('rename.cancel')}
          </Button>
          <Button
            type="submit"
            disabled={rename.isPending || target === '' || target === name}
          >
            {rename.isPending
              ? t('rename.pending')
              : locked
                ? t('rename.confirmLocked')
                : t('rename.confirm')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}
