import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { LoadError } from '@/components/LoadError'
import { ListFilterInput } from '@/components/ListFilterInput'
import { useListFilter } from '@/components/useListFilter'
import { CopyButton } from '@/components/ui/copy-button'
import { RoleGate } from '@/components/ui/RoleGate'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import {
  useAddSshKey,
  useDeleteSshKey,
  useSshKeys,
  type SshKey,
} from '../../queries/sshKeys'

/** SshKeysPage lists, adds and removes account SSH public keys. */
export function SshKeysPage() {
  const { t } = useTranslation('sshKeys')
  const { data: keys, error, refetch } = useSshKeys()
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<SshKey | null>(null)
  const filter = useListFilter(
    keys ?? [],
    (k) => `${k.name} ${k.key_type} ${k.fingerprint}`,
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <KeyGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {error && !keys ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : keys && keys.length === 0 ? (
          <EmptyState
            compact
            icon={<KeyGlassIcon className="size-5" />}
            title={t('empty')}
            action={
              <RoleGate ability="root">
                <Button type="button" size="sm" onClick={() => setAdding(true)}>
                  {t('add')}
                </Button>
              </RoleGate>
            }
          />
        ) : (
          <>
            <RoleGate ability="root">
              <Button type="button" onClick={() => setAdding(true)}>
                {t('add')}
              </Button>
            </RoleGate>
            {filter.filterable || filter.query ? (
              <ListFilterInput
                value={filter.query}
                onChange={filter.setQuery}
                matched={filter.shown.length}
              />
            ) : null}
            <ul className="divide-y rounded-md border">
              {filter.shown.map((k) => (
                <li
                  key={k.id}
                  className="flex flex-wrap items-center justify-between gap-2 p-3"
                >
                  <div className="min-w-0">
                    <p className="font-medium">{k.name}</p>
                    <p className="break-all font-mono text-xs text-muted-foreground">
                      {k.key_type} {k.fingerprint}
                      <CopyButton
                        value={k.fingerprint}
                        variant="ghost"
                        className="ml-1 align-middle"
                        aria-label={t('copyFingerprint', { name: k.name })}
                      />
                    </p>
                  </div>
                  <RoleGate ability="root">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setRemoving(k)}
                    >
                      <TrashGlassIcon className="size-4" aria-hidden="true" />
                      {t('remove')}
                    </Button>
                  </RoleGate>
                </li>
              ))}
            </ul>
          </>
        )}
      </CardContent>
      <AddKeyDialog open={adding} onClose={() => setAdding(false)} />
      <RemoveKeyDialog target={removing} onClose={() => setRemoving(null)} />
    </Card>
  )
}

function AddKeyDialog({
  open,
  onClose,
}: {
  open: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('sshKeys')
  const add = useAddSshKey()
  const [name, setName] = useState('')
  const [publicKey, setPublicKey] = useState('')
  const close = () => {
    setName('')
    setPublicKey('')
    add.reset()
    onClose()
  }
  const submit = () =>
    add.mutate(
      { name: name.trim(), public_key: publicKey.trim() },
      {
        onSuccess: () => {
          toast.add({ title: t('added'), type: 'success' })
          close()
        },
      },
    )
  return (
    <ModalShell
      open={open}
      onOpenChange={(o) => (o ? undefined : close())}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('addTitle')}</DialogTitle>
          <DialogDescription>{t('addDescription')}</DialogDescription>
        </ModalHeader>
        {add.error ? (
          <Alert variant="destructive">
            <AlertDescription>{add.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <Field>
          <FieldLabel htmlFor="ssh-key-name">{t('fields.name')}</FieldLabel>
          <Input
            id="ssh-key-name"
            value={name}
            maxLength={64}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="ssh-key-public">
            {t('fields.publicKey')}
          </FieldLabel>
          <Textarea
            id="ssh-key-public"
            rows={4}
            className="font-mono text-xs"
            placeholder={t('publicKeyPlaceholder')}
            value={publicKey}
            onChange={(e) => setPublicKey(e.target.value)}
          />
        </Field>
        <ModalFooter>
          <Button type="button" variant="outline" onClick={close}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            disabled={!name.trim() || !publicKey.trim() || add.isPending}
            onClick={submit}
          >
            {add.isPending ? t('adding') : t('add')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function RemoveKeyDialog({
  target,
  onClose,
}: {
  target: SshKey | null
  onClose: () => void
}) {
  const { t } = useTranslation('sshKeys')
  const del = useDeleteSshKey()
  const close = () => {
    del.reset()
    onClose()
  }
  return (
    <ModalShell
      open={target !== null}
      onOpenChange={(o) => (o ? undefined : close())}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('removeTitle')}</DialogTitle>
          <DialogDescription>
            {t('removeDescription', { name: target?.name ?? '' })}
          </DialogDescription>
        </ModalHeader>
        {del.error ? (
          <Alert variant="destructive">
            <AlertDescription>{del.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={close}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={del.isPending}
            onClick={() =>
              target &&
              del.mutate(target.id, {
                onSuccess: () => {
                  toast.add({ title: t('removed'), type: 'success' })
                  close()
                },
              })
            }
          >
            {del.isPending ? t('removing') : t('remove')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
