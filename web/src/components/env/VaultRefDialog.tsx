import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useSetAppVaultEnv } from '../../queries/appVaultEnv'
import { useVaultStatus } from '../../queries/vault'

const NAME_RULE = /^[A-Za-z_][A-Za-z0-9_]*$/

/** Points one variable at a Vault path and field. Only the reference is sent. */
export default function VaultRefDialog({
  app,
  existingKeys,
  onSaved,
  onClose,
}: {
  app: string
  existingKeys: Set<string>
  onSaved: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('envEditor')
  const nameId = useId()
  const pathId = useId()
  const fieldId = useId()
  const [name, setName] = useState('')
  const [path, setPath] = useState('')
  const [field, setField] = useState('')
  const status = useVaultStatus()
  const save = useSetAppVaultEnv(app)
  const connected = status.data
    ? status.data.enabled && status.data.has_credential
    : false
  const key = name.trim()
  const nameError =
    key === ''
      ? null
      : !NAME_RULE.test(key)
        ? t('add.invalidKey')
        : existingKeys.has(key)
          ? t('add.duplicate', { key })
          : null
  const incomplete =
    key === '' || path.trim() === '' || field.trim() === '' || !!nameError

  const inputs = [
    { id: nameId, label: t('vaultRef.name'), value: name, set: setName },
    { id: pathId, label: t('value.vaultPath'), value: path, set: setPath },
    { id: fieldId, label: t('value.vaultKey'), value: field, set: setField },
  ]

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('vaultRef.title')}
      subtitle={t('vaultRef.description')}
      focusBody
    >
      {!connected ? (
        <div className="space-y-4">
          {status.isPending ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('vaultRef.checking')}
            </p>
          ) : status.error ? (
            <p role="alert" className="text-sm text-destructive">
              {status.error.message}
            </p>
          ) : (
            <p className="text-sm text-muted-foreground">
              {t('vaultRef.notConnected')}{' '}
              <Link to="/settings/vault" className="underline">
                {t('vaultRef.connect')}
              </Link>
            </p>
          )}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('add.cancel')}
            </Button>
          </ModalFooter>
        </div>
      ) : (
        <form
          className="space-y-4"
          onSubmit={(event) => {
            event.preventDefault()
            if (incomplete) return
            save.mutate(
              { key, path: path.trim(), vaultKey: field.trim() },
              {
                onSuccess: () => {
                  toast.add({
                    title: t('vaultRef.done', { key }),
                    type: 'success',
                  })
                  onSaved()
                },
              },
            )
          }}
        >
          {inputs.map((input) => (
            <Field key={input.id}>
              <FieldLabel htmlFor={input.id}>{input.label}</FieldLabel>
              <Input
                id={input.id}
                value={input.value}
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                className="font-mono"
                onChange={(event) => {
                  input.set(event.target.value)
                  save.reset()
                }}
              />
              {input.id === nameId && nameError ? (
                <FieldError errors={[{ message: nameError }]} />
              ) : null}
            </Field>
          ))}
          <FieldError
            errors={save.error ? [{ message: save.error.message }] : []}
          />
          <ModalFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('add.cancel')}
            </Button>
            <Button type="submit" disabled={incomplete || save.isPending}>
              {save.isPending ? t('vaultRef.saving') : t('add.add')}
            </Button>
          </ModalFooter>
        </form>
      )}
    </ModalShell>
  )
}

// ref: 109d08ffb7ed
