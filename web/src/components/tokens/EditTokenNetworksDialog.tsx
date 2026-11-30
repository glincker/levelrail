import { useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useErrorText } from '../../lib/errorText'
import { TOKEN_NETWORKS_MAX, parseNetworkInput } from '../../lib/networkList'
import { useSetTokenNetworks } from '../../queries/tokens'
import type { TokenResource } from '../../types/token'

interface Props {
  token: TokenResource
  open: boolean
  onOpenChange: (open: boolean) => void
}

// Prefilled with the current limit; saving an empty list lifts it.
export function EditTokenNetworksDialog({ token, open, onOpenChange }: Props) {
  const { t } = useTranslation('tokenNetworks')
  const errorText = useErrorText()
  const save = useSetTokenNetworks()
  const initial = (token.allowed_networks ?? []).join(', ')
  const [text, setText] = useState(initial)
  const parsed = useMemo(() => parseNetworkInput(text), [text])
  const problem =
    parsed.invalid.length > 0
      ? t('field.invalid', { entries: parsed.invalid.join(', ') })
      : parsed.tooMany
        ? t('field.tooMany', { max: TOKEN_NETWORKS_MAX })
        : null
  const hintId = `token-networks-edit-${token.id}`

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (problem) return
    save.mutate(
      { id: token.id, networks: parsed.entries },
      {
        onSuccess: () => {
          toast.add({
            title: t(parsed.entries.length > 0 ? 'edit.saved' : 'edit.cleared'),
            type: 'success',
          })
          onOpenChange(false)
        },
      },
    )
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setText(initial)
          save.reset()
        }
        onOpenChange(next)
      }}
    >
      <DialogContent className="sm:max-w-md">
        <form
          className="space-y-3"
          onSubmit={submit}
          aria-label={t('edit.title', { name: token.name })}
        >
          <DialogHeader>
            <DialogTitle>{t('edit.title', { name: token.name })}</DialogTitle>
            <DialogDescription>{t('edit.description')}</DialogDescription>
          </DialogHeader>
          <Field>
            <FieldLabel htmlFor={`${hintId}-input`}>
              {t('field.label')}
            </FieldLabel>
            <Textarea
              id={`${hintId}-input`}
              rows={3}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              placeholder={t('field.placeholder')}
              aria-describedby={hintId}
              aria-invalid={problem ? true : undefined}
              value={text}
              onChange={(e) => {
                setText(e.target.value)
              }}
            />
            <FieldDescription id={hintId} className="text-xs">
              {t('field.hint')}
            </FieldDescription>
          </Field>
          {problem ? (
            <p role="alert" className="text-sm text-destructive">
              {problem}
            </p>
          ) : null}
          {save.isError ? (
            <Alert variant="destructive" role="alert">
              <AlertDescription>
                {errorText(save.error).message}
              </AlertDescription>
            </Alert>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                onOpenChange(false)
              }}
            >
              {t('edit.cancel')}
            </Button>
            <Button
              type="submit"
              writeAction
              disabled={save.isPending || problem !== null || text === initial}
            >
              {save.isPending ? t('edit.saving') : t('edit.save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
