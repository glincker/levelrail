import { useId, useState, type FormEvent } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useCanWriteSensitive } from '../hooks/useCanWriteSensitive'
import { useCloudflareHub } from '../queries/cloudflareHub'
import { useBackupTarget, useR2Buckets } from '../queries/cloudflareR2'
import { BrandIcon } from './BrandIcon'

// Bucket names are identifiers, not copy, so the example stays untranslated.
const EXAMPLE_BUCKET = 'my-backups'

// Same rule the server applies to a bucket name.
const BUCKET_RE = /^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/

function R2Form({ onDone }: { onDone: (targetId?: string) => void }) {
  const formId = useId()
  const t = useUntypedNamespaceT('cloudStorageForms')
  const buckets = useR2Buckets()
  const save = useBackupTarget()
  const [bucket, setBucket] = useState('')
  const [create, setCreate] = useState(false)
  const [name, setName] = useState('')
  const [ownKeys, setOwnKeys] = useState(false)
  const [keyId, setKeyId] = useState('')
  const [secret, setSecret] = useState('')
  const [error, setError] = useState<string | null>(null)
  const names = buckets.data?.buckets.map((b) => b.name) ?? []

  function submit(e: FormEvent) {
    e.preventDefault()
    // The dialog is portalled but React still bubbles submit to an outer form.
    e.stopPropagation()
    const bucketName = bucket.trim()
    const targetName = (name.trim() || `r2-${bucketName}`).trim()
    if (!BUCKET_RE.test(bucketName)) {
      setError(t('r2.errBucket'))
      return
    }
    if (ownKeys && (!keyId.trim() || !secret)) {
      setError(t('r2.errKeys'))
      return
    }
    setError(null)
    save.mutate(
      {
        bucket: bucketName,
        name: targetName,
        create_bucket: create,
        dry_run: false,
        ...(ownKeys
          ? { access_key_id: keyId.trim(), secret_access_key: secret }
          : {}),
      },
      {
        onSuccess: (res) => {
          setSecret('')
          toast.add({
            title: t('r2.created', { name: targetName }),
            type: 'success',
          })
          onDone('target' in res ? res.target.id : undefined)
        },
      },
    )
  }

  const message = error ?? (save.isError ? save.error.message : null)

  return (
    <form
      id={formId}
      onSubmit={submit}
      className="space-y-3"
      aria-label={t('r2.formLabel')}
    >
      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="r2bt-bucket">
            {create ? t('r2.newBucket') : t('r2.bucket')}
          </FieldLabel>
          {create || names.length === 0 ? (
            <Input
              id="r2bt-bucket"
              value={bucket}
              autoComplete="off"
              placeholder={EXAMPLE_BUCKET}
              onChange={(e) => {
                setBucket(e.target.value)
              }}
            />
          ) : (
            <Select
              value={bucket}
              onValueChange={(v) => {
                setBucket(v ?? '')
              }}
            >
              <SelectTrigger id="r2bt-bucket" className="w-full">
                <SelectValue placeholder={t('r2.pickBucket')} />
              </SelectTrigger>
              <SelectContent>
                {names.map((n) => (
                  <SelectItem key={n} value={n}>
                    {n}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </Field>
        <Field>
          <FieldLabel htmlFor="r2bt-name">{t('r2.targetName')}</FieldLabel>
          <Input
            id="r2bt-name"
            value={name}
            autoComplete="off"
            placeholder={bucket ? `r2-${bucket}` : 'r2-backups'}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </Field>
      </div>
      <div className="flex flex-wrap gap-x-6 gap-y-2">
        <Field orientation="horizontal" className="w-auto">
          <Checkbox
            id="r2bt-create"
            checked={create}
            onCheckedChange={(v) => {
              setCreate(v === true)
              setBucket('')
            }}
          />
          <FieldLabel htmlFor="r2bt-create">{t('r2.createBucket')}</FieldLabel>
        </Field>
        <Field orientation="horizontal" className="w-auto">
          <Checkbox
            id="r2bt-own"
            checked={ownKeys}
            onCheckedChange={(v) => {
              setOwnKeys(v === true)
            }}
          />
          <FieldLabel htmlFor="r2bt-own">{t('r2.ownKeys')}</FieldLabel>
        </Field>
      </div>
      {ownKeys ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor="r2bt-key-id">{t('r2.accessKeyId')}</FieldLabel>
            <SecretInput
              id="r2bt-key-id"
              value={keyId}
              onChange={(e) => {
                setKeyId(e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="r2bt-secret">
              {t('r2.secretAccessKey')}
            </FieldLabel>
            <SecretInput
              id="r2bt-secret"
              value={secret}
              onChange={(e) => {
                setSecret(e.target.value)
              }}
            />
          </Field>
        </div>
      ) : (
        <p className="text-muted-foreground text-xs">{t('r2.mintHint')}</p>
      )}
      {message ? (
        <p role="alert" className="text-destructive text-sm">
          {message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="submit" form={formId} disabled={save.isPending}>
          {save.isPending ? t('r2.saving') : t('r2.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

// Shown only with a connected Cloudflare hub and the write:sensitive ability the endpoint needs.
export function R2BackupTargetDialog({
  onCreated,
}: {
  onCreated?: (targetId: string) => void
} = {}) {
  const t = useUntypedNamespaceT('cloudStorageForms')
  const hub = useCloudflareHub()
  const canWrite = useCanWriteSensitive()
  const [open, setOpen] = useState(false)
  if (!hub.data?.connected || !canWrite) return null

  return (
    <>
      <Button
        type="button"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <BrandIcon name="cloudflare" className="size-4" />
        {t('r2.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('r2.title')}
        subtitle={t('r2.description')}
        focusBody
      >
        <div className="grid gap-4">
          <R2Form
            onDone={(id) => {
              setOpen(false)
              if (id) onCreated?.(id)
            }}
          />
        </div>
      </ModalShell>
    </>
  )
}

// ref: 5d0c12522105
