import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { CodeBlock } from '@/components/ui/code-block'
import { toast } from '@/components/ui/toast'
import { LoadError } from '../LoadError'
import type { GrantResult, GrantTemplate } from '../../types/databaseAccess'
import { useGrantAccess } from '../../queries/databaseAccess'
import { tokenListQueryOptions } from '../../queries/tokens'
import { userListQueryOptions } from '../../queries/users'

type PrincipalType = 'user' | 'token'

/** GrantDialog applies a database scoped IAM template to a user or token, previewing the exact policy first. */
export function GrantDialog({
  databaseName,
  open,
  onOpenChange,
  templates,
}: {
  databaseName: string
  open: boolean
  onOpenChange: (open: boolean) => void
  templates: GrantTemplate[]
}) {
  const { t } = useTranslation('databaseAccess')
  const grant = useGrantAccess(databaseName)
  const users = useQuery({ ...userListQueryOptions(), enabled: open })
  const tokens = useQuery({ ...tokenListQueryOptions(), enabled: open })
  const [type, setType] = useState<PrincipalType>('user')
  const [principal, setPrincipal] = useState('')
  const [template, setTemplate] = useState<GrantTemplate>('database-read-only')
  const [preview, setPreview] = useState<GrantResult | null>(null)

  const principals = type === 'user' ? users : tokens
  const options =
    type === 'user'
      ? (users.data ?? []).map((u) => ({
          id: u.id,
          label: u.display_name || u.email,
        }))
      : (tokens.data ?? [])
          .filter((tok) => !tok.revoked_at)
          .map((tok) => ({ id: tok.id, label: tok.name }))

  function run(previewOnly: boolean) {
    grant.mutate(
      {
        template,
        principal_type: type,
        principal_id: principal,
        preview: previewOnly,
      },
      {
        onSuccess: (res) => {
          if (previewOnly) {
            setPreview(res)
            return
          }
          toast.add({ title: t('grant.appliedToast'), type: 'success' })
          setPreview(null)
          onOpenChange(false)
        },
        onError: (err) =>
          toast.add({
            title: t('grant.failedToast'),
            description: err.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('grant.title')}
      subtitle={t('grant.description')}
      focusBody
    >
      <div className="grid gap-4">
        <div className="space-y-4">
          {principals.isLoadingError ? (
            <LoadError
              error={principals.error}
              onRetry={() => void principals.refetch()}
            />
          ) : null}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field>
              <FieldLabel>{t('grant.principalType')}</FieldLabel>
              <Select
                value={type}
                onValueChange={(v) => {
                  setType(v as PrincipalType)
                  setPrincipal('')
                  setPreview(null)
                }}
              >
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="user">{t('grant.user')}</SelectItem>
                  <SelectItem value="token">{t('grant.token')}</SelectItem>
                </SelectContent>
              </Select>
            </Field>
            <Field>
              <FieldLabel>{t('grant.principal')}</FieldLabel>
              <Select
                value={principal}
                onValueChange={(v) => {
                  setPrincipal(v ?? '')
                  setPreview(null)
                }}
              >
                <SelectTrigger className="w-full">
                  <SelectValue placeholder={t('grant.principal')} />
                </SelectTrigger>
                <SelectContent>
                  {options.map((o) => (
                    <SelectItem key={o.id} value={o.id}>
                      {o.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          </div>
          <Field>
            <FieldLabel>{t('grant.template')}</FieldLabel>
            <Select
              value={template}
              onValueChange={(v) => {
                setTemplate(v as GrantTemplate)
                setPreview(null)
              }}
            >
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {templates.map((tpl) => (
                  <SelectItem key={tpl} value={tpl}>
                    {t(`grant.templates.${tpl}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">
              {t(`grant.templateHint.${template}`)}
            </p>
          </Field>
          {preview ? (
            <div className="space-y-1">
              <p className="text-xs font-medium">{t('grant.previewTitle')}</p>
              <CodeBlock
                code={JSON.stringify(preview.document, null, 2)}
                language="json"
                maxHeight="sm"
              />
              {preview.notes.map((n) => (
                <p key={n} className="text-xs text-muted-foreground">
                  {n}
                </p>
              ))}
            </div>
          ) : null}
        </div>
        <ModalFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t('users.cancel')}
          </Button>
          <Button
            variant="outline"
            disabled={!principal || grant.isPending}
            onClick={() => run(true)}
          >
            {t('grant.preview')}
          </Button>
          <Button
            disabled={!principal || !preview || grant.isPending}
            onClick={() => run(false)}
          >
            {t('grant.apply')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
