import { useId, useState, type SubmitEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SecretInput } from '@/components/ui/secret-input'
import { toast } from '@/components/ui/toast'
import { useSetBackupTargetKeys } from '../queries/backupTargets'
import type { BackupTarget } from '../types/backupTarget'

// Only S3 style targets can borrow a saved key, so only they can take one back.
const KEY_PAIR_PROVIDERS: BackupTarget['provider'][] = ['aws', 'r2', 'custom']

const SOURCE_KEYS: Record<string, string> = {
  cloudaccount: 'ownKeys.source.cloudAccount',
  nodeprovider: 'ownKeys.source.nodeProvider',
  backup: 'ownKeys.source.backupTarget',
}

export function BorrowedKeyBadge({
  target,
  targets,
}: {
  target: BackupTarget
  targets: BackupTarget[]
}) {
  const { t } = useTranslation('backups')
  if (!target.uses_connection) return null
  const [kind = '', ...rest] = (target.connection_ref ?? '').split(':')
  const id = rest.join(':')
  const key = SOURCE_KEYS[kind]
  const name =
    kind === 'backup' ? (targets.find((x) => x.id === id)?.name ?? id) : id
  return (
    <Badge variant="outline" className="max-w-full whitespace-normal">
      {key && name ? t(key, { name }) : t('ownKeys.source.saved')}
    </Badge>
  )
}

export function SetOwnKeysButton({ target }: { target: BackupTarget }) {
  const { t } = useTranslation('backups')
  const [open, setOpen] = useState(false)
  if (!target.uses_connection || !KEY_PAIR_PROVIDERS.includes(target.provider))
    return null
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('ownKeys.action')}
      </Button>
      {open ? (
        <OwnKeysModal
          target={target}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </>
  )
}

function OwnKeysModal({
  target,
  onClose,
}: {
  target: BackupTarget
  onClose: () => void
}) {
  const { t } = useTranslation('backups')
  const id = useId()
  const save = useSetBackupTargetKeys()
  const [accessKey, setAccessKey] = useState('')
  const [secretKey, setSecretKey] = useState('')
  const ready = accessKey.trim() !== '' && secretKey !== ''

  function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!ready || save.isPending) return
    save.mutate(
      {
        target,
        access_key_id: accessKey.trim(),
        secret_access_key: secretKey,
      },
      {
        onSuccess: () => {
          toast.add({
            title: t('ownKeys.saved', { name: target.name }),
            type: 'success',
          })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
      title={t('ownKeys.title', { name: target.name })}
      subtitle={t('ownKeys.description', { bucket: target.bucket })}
    >
      <form id={id} onSubmit={submit} className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor={`${id}-access`}>
            {t('ownKeys.accessKeyId')}
          </FieldLabel>
          <Input
            id={`${id}-access`}
            required
            autoComplete="off"
            spellCheck={false}
            value={accessKey}
            onChange={(e) => {
              setAccessKey(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`${id}-secret`}>
            {t('ownKeys.secretAccessKey')}
          </FieldLabel>
          <SecretInput
            id={`${id}-secret`}
            required
            autoComplete="off"
            value={secretKey}
            onChange={(e) => {
              setSecretKey(e.target.value)
            }}
          />
        </Field>
        {save.isError ? (
          <p role="alert" className="text-sm text-destructive sm:col-span-2">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter status={t('ownKeys.writeOnly')}>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('ownKeys.cancel')}
          </Button>
          <Button type="submit" form={id} disabled={!ready || save.isPending}>
            {save.isPending ? t('ownKeys.saving') : t('ownKeys.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 058413c68a04
