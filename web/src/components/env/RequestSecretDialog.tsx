import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { DialogTrigger } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  useCreateSecretRequest,
  useRevokeSecretRequest,
  useSecretRequests,
} from '../../queries/secretRequests'

const DEFAULT_HOURS = 24

export function RequestSecretDialog({
  appName,
}: Readonly<{ appName: string }>) {
  const { t } = useTranslation('secretShare')
  const [open, setOpen] = useState(false)
  const [fields, setFields] = useState('')
  const [note, setNote] = useState('')
  // Held only in component state: closing the dialog drops it for good.
  const [link, setLink] = useState<string | null>(null)
  const list = useSecretRequests(appName)
  const create = useCreateSecretRequest(appName)
  const revoke = useRevokeSecretRequest(appName)
  const names = fields.split(/[\s,]+/).filter(Boolean)
  const items = list.data?.items ?? []

  const submit = () => {
    if (names.length === 0) return
    create.mutate(
      { fields: names, note, ttlHours: DEFAULT_HOURS },
      {
        onSuccess: (out) => {
          setLink(`${window.location.origin}${out.path}`)
          create.reset()
        },
      },
    )
  }
  const change = (next: boolean) => {
    setOpen(next)
    if (!next) {
      setLink(null)
      setFields('')
      setNote('')
      create.reset()
    }
  }

  return (
    <div className="space-y-2">
      <ModalShell
        open={open}
        onOpenChange={change}
        size="md"
        keepOpenOnOutsidePress={link !== null}
        title={t('request.title')}
        subtitle={t('request.description')}
        trigger={
          <DialogTrigger
            render={<Button type="button" size="sm" variant="outline" />}
          >
            {t('request.open')}
          </DialogTrigger>
        }
      >
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          {link ? (
            <div className="space-y-2" role="status">
              <p className="text-sm font-medium">{t('create.once')}</p>
              <CodeBlock code={link} label={t('create.linkLabel')} />
            </div>
          ) : (
            <>
              <div className="space-y-1">
                <Label htmlFor="secret-request-fields">
                  {t('request.fields')}
                </Label>
                <Input
                  id="secret-request-fields"
                  value={fields}
                  placeholder="STRIPE_KEY"
                  className="font-mono"
                  onChange={(e) => {
                    setFields(e.target.value)
                  }}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="secret-request-note">{t('request.note')}</Label>
                <Input
                  id="secret-request-note"
                  value={note}
                  maxLength={500}
                  onChange={(e) => {
                    setNote(e.target.value)
                  }}
                />
              </div>
              {create.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {create.error.message}
                </p>
              ) : null}
            </>
          )}
          <ModalFooter>
            {link ? (
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  change(false)
                }}
              >
                {t('create.done')}
              </Button>
            ) : (
              <Button
                type="button"
                size="sm"
                disabled={names.length === 0 || create.isPending}
                onClick={submit}
              >
                {create.isPending ? t('create.creating') : t('create.submit')}
              </Button>
            )}
          </ModalFooter>
        </form>
      </ModalShell>
      {items.length > 0 ? (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {items.map((r) => (
            <li
              key={r.id}
              className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
            >
              <div className="min-w-0 text-sm">
                <p className="font-mono break-all">{r.fields.join(', ')}</p>
                <p className="text-xs text-muted-foreground">
                  {t('request.waiting', {
                    who: r.requested_by,
                    when: formatAbsolute(r.expires_at),
                  })}
                </p>
              </div>
              <ConfirmAction
                trigger={(openConfirm) => (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={openConfirm}
                  >
                    {t('create.delete')}
                  </Button>
                )}
                title={t('request.revokeTitle')}
                consequences={[t('request.revokeConsequence')]}
                confirmLabel={t('create.delete')}
                pending={revoke.isPending}
                error={revoke.error?.message}
                onConfirm={(close) => {
                  revoke.mutate(r.id, { onSuccess: close })
                }}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

// ref: b98cbf93ee6c
