import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PaletteGlassIcon, SaveGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { SettingRow } from '../settingsKit/SettingRow'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import {
  useBrandSettings,
  useUpdateBrandSettings,
  type BrandFields,
} from '../../queries/brandSettings'

const HEX = /^#[0-9a-fA-F]{6}$/

const TEXT_FIELDS = [
  'name',
  'support_url',
  'support_email',
  'docs_url',
  'discussions_url',
] as const

const COLOR_FIELDS = ['primary_color', 'primary_color_dark'] as const

/** BrandSettingsCard edits the name, colors, logo and links the dashboard shows. Empty fields inherit the brand file. */
export function BrandSettingsCard() {
  const { data } = useBrandSettings()
  if (!data) return null
  return <BrandSettingsForm saved={data.overrides} base={data.base} />
}

function BrandSettingsForm({
  saved,
  base,
}: {
  saved: BrandFields
  base: BrandFields
}) {
  const { t } = useTranslation('brandSettings')
  const { t: ts } = useTranslation(['settings', 'settingsSections'])
  const [edits, setEdits] = useState<BrandFields | null>(null)
  const update = useUpdateBrandSettings()
  const draft = edits ?? saved
  const set = (patch: Partial<BrandFields>) => setEdits({ ...draft, ...patch })
  const labels = {
    name: t('fields.name'),
    support_url: t('fields.supportUrl'),
    support_email: t('fields.supportEmail'),
    docs_url: t('fields.docsUrl'),
    discussions_url: t('fields.discussionsUrl'),
    primary_color: t('fields.primaryColor'),
    primary_color_dark: t('fields.primaryColorDark'),
  }
  const colorInvalid = (v: string) => v.trim() !== '' && !HEX.test(v.trim())
  const invalid = COLOR_FIELDS.some((k) => colorInvalid(draft[k]))
  const dirty = edits !== null

  const save = (next: BrandFields) =>
    update.mutate(next, {
      onSuccess: () => {
        setEdits(null)
        toast.add({ title: t('saved'), type: 'success' })
      },
    })

  const customName = saved.name.trim()
  const modified = (Object.keys(EMPTY) as (keyof BrandFields)[]).some(
    (k) => saved[k].trim() !== '',
  )
  const summary = modified
    ? ts('general.sections.branding.summaryCustom', {
        ns: 'settingsSections',
        name: customName || base.name,
      })
    : ts('general.sections.branding.summaryDefault', { ns: 'settingsSections' })

  return (
    <SettingsSection
      id="branding"
      icon={<PaletteGlassIcon size="1.4em" />}
      title={ts('general.sections.branding.title', { ns: 'settingsSections' })}
      description={t('description')}
      summary={summary}
      modified={modified}
      keywords={ts('general.sections.branding.keywords', {
        ns: 'settingsSections',
      })}
    >
      {update.error ? (
        <div className="px-4 py-3">
          <Alert variant="destructive">
            <AlertDescription>{update.error.message}</AlertDescription>
          </Alert>
        </div>
      ) : null}
      {TEXT_FIELDS.map((k) => (
        <SettingRow
          key={k}
          label={labels[k]}
          htmlFor={`brand-${k}`}
          control={
            <Input
              id={`brand-${k}`}
              value={draft[k]}
              onChange={(e) => set({ [k]: e.target.value })}
              placeholder={base[k]}
              className="sm:w-72"
            />
          }
        />
      ))}
      {COLOR_FIELDS.map((k) => (
        <SettingRow
          key={k}
          label={labels[k]}
          htmlFor={`brand-${k}`}
          control={
            <Input
              id={`brand-${k}`}
              value={draft[k]}
              onChange={(e) => set({ [k]: e.target.value })}
              placeholder={base[k]}
              aria-invalid={colorInvalid(draft[k])}
              className="sm:w-40"
            />
          }
        >
          {colorInvalid(draft[k]) ? (
            <FieldError>{t('invalidColor')}</FieldError>
          ) : null}
        </SettingRow>
      ))}
      <SettingRow
        label={t('fields.logoSvg')}
        htmlFor="brand-logo_svg"
        hint={t('logoHint')}
      >
        <Textarea
          id="brand-logo_svg"
          rows={4}
          className="font-mono text-xs"
          value={draft.logo_svg}
          onChange={(e) => set({ logo_svg: e.target.value })}
        />
      </SettingRow>
      <div className="flex flex-wrap gap-2 px-4 py-3">
        <Button
          type="button"
          disabled={!dirty || invalid || update.isPending}
          onClick={() => save(draft)}
        >
          <SaveGlassIcon size="1.4em" />
          {update.isPending ? t('saving') : t('save')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={update.isPending}
          onClick={() => save(EMPTY)}
        >
          {t('reset')}
        </Button>
      </div>
    </SettingsSection>
  )
}

const EMPTY: BrandFields = {
  name: '',
  primary_color: '',
  primary_color_dark: '',
  logo_svg: '',
  support_url: '',
  support_email: '',
  docs_url: '',
  discussions_url: '',
}
