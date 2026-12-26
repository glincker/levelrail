import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useCreateTemplateSource } from '../../../queries/templateSources'
import { isSshUrl, nameFromUrl } from './sourceUrl'
import { sourceNameProblem } from '../../../lib/formChecks'
import { FieldProblem } from '../../FieldProblem'

export function AddTemplateSourceDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('templateSources')
  const create = useCreateTemplateSource()
  const [url, setUrl] = useState('')
  const [typedName, setTypedName] = useState<string | null>(null)
  const [ref, setRef] = useState('')
  const [keyApp, setKeyApp] = useState('')
  const name = typedName ?? nameFromUrl(url)
  const ssh = isSshUrl(url)
  const nameProblem = sourceNameProblem(name.trim())
  const ready =
    url.trim() !== '' &&
    name.trim() !== '' &&
    !nameProblem &&
    (!ssh || keyApp.trim() !== '')

  function submit(e: FormEvent) {
    e.preventDefault()
    if (!ready || create.isPending) return
    create.mutate(
      {
        name: name.trim(),
        git_url: url.trim(),
        ref: ref.trim() || undefined,
        deploy_key_app: ssh ? keyApp.trim() : undefined,
      },
      {
        onSuccess: (s) => {
          toast.add({
            type: 'success',
            title: t('add.done', { name: s.name }),
          })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('add.title')}
      subtitle={t('add.description')}
      keepOpenOnOutsidePress
      focusBody
    >
      <form onSubmit={submit} className="space-y-4">
        <Field>
          <FieldLabel htmlFor="template-source-url">{t('add.url')}</FieldLabel>
          <Input
            id="template-source-url"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://github.com/acme/templates.git"
            autoComplete="off"
            spellCheck={false}
            aria-describedby="template-source-url-hint"
          />
          <FieldDescription id="template-source-url-hint">
            {t('add.urlHint')}
          </FieldDescription>
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor="template-source-name">
              {t('add.name')}
            </FieldLabel>
            <Input
              id="template-source-name"
              value={name}
              onChange={(e) => setTypedName(e.target.value)}
              maxLength={40}
              autoComplete="off"
              spellCheck={false}
              aria-describedby="template-source-name-hint"
              aria-invalid={nameProblem !== null}
            />
            <FieldProblem problem={nameProblem} />
            <FieldDescription id="template-source-name-hint">
              {t('add.nameHint')}
            </FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="template-source-ref">
              {t('add.ref')}
            </FieldLabel>
            <Input
              id="template-source-ref"
              value={ref}
              onChange={(e) => setRef(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              aria-describedby="template-source-ref-hint"
            />
            <FieldDescription id="template-source-ref-hint">
              {t('add.refHint')}
            </FieldDescription>
          </Field>
        </div>
        {ssh ? (
          <Field>
            <FieldLabel htmlFor="template-source-key">
              {t('add.keyApp')}
            </FieldLabel>
            <Input
              id="template-source-key"
              value={keyApp}
              onChange={(e) => setKeyApp(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              aria-describedby="template-source-key-hint"
            />
            <FieldDescription id="template-source-key-hint">
              {t('add.keyAppHint')}
            </FieldDescription>
          </Field>
        ) : null}
        {create.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{create.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter status={t('add.footer')}>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="submit"
            writeAction
            disabled={!ready}
            loading={create.isPending}
          >
            {t('add.submit')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 406110a598b4
