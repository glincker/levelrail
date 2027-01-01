import { useState } from 'react'
import { WhyDisabled } from './WhyDisabled'
import { PlusGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { InfoTip } from '@/components/kit'
import { useCreateModelKey } from '../queries/modelKeys'
import {
  buildKeyRequest,
  EMPTY_KEY_FORM,
  EXPIRY_PRESETS,
  type KeyForm,
} from '../lib/modelKeyForm'
import { modelKeyNameProblem } from '../lib/formChecks'
import { FieldProblem } from './FieldProblem'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

// Creates a named key. The plaintext comes back once and is handed to
// onCreated, which shows it in the reveal dialog.
export function CreateModelKeyDialog({
  modelName,
  onCreated,
}: {
  modelName: string
  onCreated: (apiKey: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState<KeyForm>(EMPTY_KEY_FORM)
  const create = useCreateModelKey(modelName)
  const t = useUntypedNamespaceT('models')

  function set(field: keyof KeyForm, value: string) {
    setForm((f) => ({ ...f, [field]: value }))
  }

  const nameProblem = modelKeyNameProblem(form.name.trim())

  function submit() {
    if (nameProblem) return
    create.mutate(buildKeyRequest(form, Date.now()), {
      onSuccess: (res) => {
        setOpen(false)
        setForm(EMPTY_KEY_FORM)
        onCreated(res.api_key)
      },
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) create.reset()
      }}
      size="sm"
      trigger={
        <DialogTrigger render={<Button size="sm" variant="outline" />}>
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('keyForm.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('keyForm.title', { name: modelName })}</DialogTitle>
          <DialogDescription>{t('keyForm.description')}</DialogDescription>
        </ModalHeader>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Field>
            <FieldLabel htmlFor="key-name">{t('keyForm.name')}</FieldLabel>
            <Input
              id="key-name"
              value={form.name}
              placeholder="ci-runner"
              autoComplete="off"
              aria-invalid={nameProblem !== null}
              onChange={(e) => {
                set('name', e.target.value)
              }}
            />
            <FieldProblem problem={nameProblem} />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field>
              <FieldLabel htmlFor="key-rpm">
                {t('keyForm.rpm')}
                <InfoTip label={t('keyForm.rpmAbout')}>
                  {t('keyForm.rpmHelp')}
                </InfoTip>
              </FieldLabel>
              <Input
                id="key-rpm"
                inputMode="numeric"
                value={form.rpm}
                onChange={(e) => {
                  set('rpm', e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="key-tpm">
                {t('keyForm.tpm')}
                <InfoTip label={t('keyForm.tpmAbout')}>
                  {t('keyForm.tpmHelp')}
                </InfoTip>
              </FieldLabel>
              <Input
                id="key-tpm"
                inputMode="numeric"
                value={form.tpm}
                onChange={(e) => {
                  set('tpm', e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="key-tpd">
                {t('keyForm.tpd')}
                <InfoTip label={t('keyForm.tpdAbout')}>
                  {t('keyForm.tpdHelp')}
                </InfoTip>
              </FieldLabel>
              <Input
                id="key-tpd"
                inputMode="numeric"
                value={form.tpd}
                onChange={(e) => {
                  set('tpd', e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="key-parallel">
                {t('keyForm.parallel')}
                <InfoTip label={t('keyForm.parallelAbout')}>
                  {t('keyForm.parallelHelp')}
                </InfoTip>
              </FieldLabel>
              <Input
                id="key-parallel"
                inputMode="numeric"
                value={form.maxParallel}
                onChange={(e) => {
                  set('maxParallel', e.target.value)
                }}
              />
            </Field>
          </div>
          <FieldHint>{t('keyForm.softNote')}</FieldHint>
          <Field>
            <FieldLabel htmlFor="key-expires">
              {t('keyForm.expires')}
            </FieldLabel>
            <div
              role="group"
              aria-label={t('keyForm.expires')}
              className="flex flex-wrap gap-1.5"
            >
              {EXPIRY_PRESETS.map((p) => (
                <Button
                  key={p.id}
                  type="button"
                  size="xs"
                  aria-pressed={form.expiresDays === p.days}
                  variant={form.expiresDays === p.days ? 'default' : 'outline'}
                  onClick={() => {
                    set('expiresDays', p.days)
                  }}
                >
                  {t(`keyForm.expiry.${p.id}`)}
                </Button>
              ))}
            </div>
            <Input
              id="key-expires"
              inputMode="decimal"
              value={form.expiresDays}
              placeholder={t('keyForm.neverPlaceholder')}
              onChange={(e) => {
                set('expiresDays', e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="key-paths">{t('keyForm.paths')}</FieldLabel>
            <Input
              id="key-paths"
              value={form.allowPaths}
              placeholder="/v1/chat/completions, /v1/embeddings"
              onChange={(e) => {
                set('allowPaths', e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="key-models">{t('keyForm.models')}</FieldLabel>
            <Input
              id="key-models"
              value={form.allowModels}
              placeholder={t('keyForm.anyPlaceholder')}
              onChange={(e) => {
                set('allowModels', e.target.value)
              }}
            />
          </Field>
          {create.error ? (
            <p role="alert" className="text-sm text-destructive">
              {create.error.message}
            </p>
          ) : null}
          <ModalFooter
            status={
              <WhyDisabled
                reasons={[
                  form.name.trim() === '' && 'name',
                  nameProblem !== null && 'nameInvalid',
                ]}
              />
            }
          >
            <Button
              type="submit"
              disabled={
                form.name.trim() === '' ||
                nameProblem !== null ||
                create.isPending
              }
            >
              {t('keyForm.submit')}
            </Button>
          </ModalFooter>
        </form>
      </div>
    </ModalShell>
  )
}
