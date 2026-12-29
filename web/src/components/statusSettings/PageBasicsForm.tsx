import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { ApiError } from '../../lib/apiError'
import { brandingValid } from '../../lib/statusPageHelpers'
import {
  useSaveStatusPageSettings,
  type StatusPageSettings,
} from '../../queries/statusPage'
import { StatusBrandingFields } from '../StatusBrandingFields'
import { Gate } from './Gate'
import { StatusLivePreview } from './StatusLivePreview'
import { brandingOf } from './brandingOf'

export interface DraftFormProps {
  /** Saved settings with the unsaved edits applied. */
  settings: StatusPageSettings
  onDraft: (patch: Partial<StatusPageSettings> | null) => void
  onFixDomain: () => void
  /** The page preview is covered by the sheet, so it repeats inside. */
  preview: boolean
}

function useSaveDraft({ settings, onDraft }: DraftFormProps) {
  const { t } = useTranslation('statusPage')
  const save = useSaveStatusPageSettings()
  return {
    save,
    submit: () => {
      const b = brandingOf(settings)
      save.mutate(
        {
          ...settings,
          accent: b.accent.trim(),
          logo_url: b.logo_url.trim(),
          about: b.about.trim(),
          website: b.website.trim(),
        },
        {
          onSuccess: () => {
            onDraft(null)
            toast.add({ title: t('settings.saved'), type: 'success' })
          },
        },
      )
    },
  }
}

function SaveRow({
  save,
  valid,
  onFixDomain,
}: {
  save: ReturnType<typeof useSaveStatusPageSettings>
  valid: boolean
  onFixDomain: () => void
}) {
  const { t } = useTranslation('statusPage')
  const { can } = useAbilities()
  return (
    <div className="space-y-2">
      {save.isError ? (
        <div role="alert" className="space-y-1">
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
          {save.error instanceof ApiError &&
          [403, 409].includes(save.error.status) ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={onFixDomain}
            >
              {t('domain.change')}
            </Button>
          ) : null}
        </div>
      ) : null}
      <Gate reason={can('write') ? null : t('perm.write')}>
        {({ disabled, describedBy }) => (
          <Button
            type="submit"
            size="sm"
            aria-describedby={describedBy}
            disabled={disabled || !valid || save.isPending}
          >
            {save.isPending ? t('settings.saving') : t('settings.save')}
          </Button>
        )}
      </Gate>
    </div>
  )
}

export function PageBasicsForm(props: DraftFormProps) {
  const { settings, onDraft, onFixDomain, preview } = props
  const { t } = useTranslation('statusPage')
  const { save, submit } = useSaveDraft(props)
  return (
    <div className="space-y-4 pt-3">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <label
          className="flex items-center gap-3 text-sm font-medium"
          htmlFor="sp-enabled"
        >
          <Switch
            id="sp-enabled"
            checked={settings.enabled}
            onCheckedChange={(enabled) => {
              onDraft({ enabled })
            }}
          />
          {t('settings.publish')}
        </label>
        <Field>
          <FieldLabel htmlFor="sp-title">{t('settings.title')}</FieldLabel>
          <Input
            id="sp-title"
            value={settings.title}
            placeholder={t('settings.titlePlaceholder')}
            onChange={(e) => {
              onDraft({ title: e.target.value })
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="sp-desc">{t('settings.description')}</FieldLabel>
          <Textarea
            id="sp-desc"
            rows={2}
            value={settings.description}
            onChange={(e) => {
              onDraft({ description: e.target.value })
            }}
          />
        </Field>
        <SaveRow save={save} valid onFixDomain={onFixDomain} />
      </form>
      {preview ? <StatusLivePreview settings={settings} /> : null}
    </div>
  )
}

export function BrandingForm(props: DraftFormProps) {
  const { settings, onDraft, onFixDomain, preview } = props
  const { save, submit } = useSaveDraft(props)
  const branding = brandingOf(settings)
  return (
    <div className="space-y-4 pt-3">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <StatusBrandingFields value={branding} onChange={onDraft} />
        <SaveRow
          save={save}
          valid={brandingValid(branding)}
          onFixDomain={onFixDomain}
        />
      </form>
      {preview ? <StatusLivePreview settings={settings} /> : null}
    </div>
  )
}

// ref: 72392c1e6e96
