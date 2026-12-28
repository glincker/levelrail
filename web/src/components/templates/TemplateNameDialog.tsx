import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import type { useNamedTemplateDeploy } from '../../hooks/useDeployTemplateNow'
import { APP_NAME_PATTERN } from '../../lib/newApp'
import {
  useServiceTemplate,
  type ServiceTemplateListItem,
} from '../../queries/serviceTemplates'

type NamedDeploy = ReturnType<typeof useNamedTemplateDeploy>

/** Asks for the app name, prefilled, before a template is installed. */
export function TemplateNameDialog({ deploy }: { deploy: NamedDeploy }) {
  const { t } = useTranslation('templates')
  const { template } = deploy
  if (!template) return null
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) deploy.close()
      }}
      size="sm"
      keepOpenOnOutsidePress
      focusBody
      title={t('nameDialog.title', { name: template.name })}
    >
      <NameForm key={template.id} template={template} deploy={deploy} />
    </ModalShell>
  )
}

function NameForm({
  template,
  deploy,
}: {
  template: ServiceTemplateListItem
  deploy: NamedDeploy
}) {
  const { t } = useTranslation('templates')
  const detail = useServiceTemplate(template.id)
  const [name, setName] = useState(template.id.slice(0, 63))
  const trimmed = name.trim()
  const valid = APP_NAME_PATTERN.test(trimmed)
  const error = detail.error ?? deploy.error

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid && detail.data) deploy.submit(trimmed, detail.data.compose)
      }}
    >
      <Field>
        <FieldLabel htmlFor="template-deploy-name">
          {t('wizard.name')}
        </FieldLabel>
        <Input
          id="template-deploy-name"
          value={name}
          aria-invalid={!valid}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
        <FieldHint>{t('wizard.nameHint')}</FieldHint>
        {valid ? null : <FieldError>{t('nameDialog.invalidName')}</FieldError>}
      </Field>
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      ) : null}
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={deploy.isPending}
          onClick={deploy.close}
        >
          {t('nameDialog.cancel')}
        </Button>
        <Button
          type="submit"
          disabled={!valid || !detail.data || deploy.isPending}
        >
          {deploy.isPending ? t('wizard.deploying') : t('wizard.deploy')}
        </Button>
      </ModalFooter>
    </form>
  )
}

// ref: 7591f1c61689
