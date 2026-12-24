import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PaletteGlassIcon, SaveGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { StickySaveBar } from '@/components/ui/sticky-save-bar'
import { PendingSection } from './general/PendingSection'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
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

// Name and colors share the first row, links fill the two below.
const FIELD_ORDER = [
  'name',
  ...COLOR_FIELDS,
  ...TEXT_FIELDS.filter((k) => k !== 'name'),
] as const

// A native color input only accepts a full hex value, else it shows black.
const swatch = (value: string, fallback: string) =>
  HEX.test(value.trim()) ? value.trim() : fallback

const isColorField = (k: keyof BrandFields) =>
  (COLOR_FIELDS as readonly string[]).includes(k)

/** BrandSettingsCard edits the name, colors, logo and links the dashboard shows. Empty fields inherit the brand file. */
export function BrandSettingsCard({ onDirtyChange }: DirtyProps) {
  const { data, isError } = useBrandSettings()
  const { t } = useTranslation('settingsSections')
  if (!data) {
    return (
      <PendingSection
        id="branding"
        icon={<PaletteGlassIcon size="1.4em" />}
        title={t('general.sections.branding.title')}
        failed={isError}
      />
    )
  }
  return (
    <BrandSettingsForm
      saved={data.overrides}
      base={data.base}
      onDirtyChange={onDirtyChange}
    />
  )
}

interface DirtyProps {
  onDirtyChange?: (dirty: boolean) => void
}

function BrandSettingsForm({
  saved,
  base,
  onDirtyChange,
}: DirtyProps & {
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
  const dirtyCount = (Object.keys(EMPTY) as (keyof BrandFields)[]).filter(
    (k) => draft[k] !== saved[k],
  ).length
  const [confirmReset, setConfirmReset] = useState(false)

  useEffect(() => {
    onDirtyChange?.(dirtyCount > 0)
  }, [dirtyCount, onDirtyChange])

  const save = (next: BrandFields) =>
    update.mutate(next, {
      onSuccess: () => {
        setEdits(null)
        setConfirmReset(false)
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
      info={t('description')}
      summary={summary}
      modified={modified}
      status={
        dirtyCount > 0 ? (
          <span className="text-sm text-warning">
            {ts('general.tabs.unsaved', { ns: 'settingsSections' })}
          </span>
        ) : null
      }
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
      <div className="grid gap-x-4 gap-y-3 px-4 py-4 @min-[58rem]/page:grid-cols-[minmax(0,1.85fr)_minmax(0,1fr)]">
        <div className="grid content-start gap-x-4 gap-y-3 sm:grid-cols-6">
          {FIELD_ORDER.map((k) => {
            const bad = isColorField(k) && colorInvalid(draft[k])
            return (
              <Field
                key={k}
                className={
                  k.endsWith('_url') || k === 'support_email'
                    ? 'sm:col-span-3'
                    : 'sm:col-span-2'
                }
              >
                <FieldLabel htmlFor={`brand-${k}`}>{labels[k]}</FieldLabel>
                <div className="flex items-center gap-2">
                  <Input
                    id={`brand-${k}`}
                    value={draft[k]}
                    onChange={(e) => set({ [k]: e.target.value })}
                    placeholder={base[k]}
                    aria-invalid={bad}
                  />
                  {isColorField(k) ? (
                    <input
                      type="color"
                      aria-label={t('pickColor', { field: labels[k] })}
                      value={swatch(draft[k], base[k])}
                      onChange={(e) => set({ [k]: e.target.value })}
                      className="h-9 w-12 shrink-0 cursor-pointer rounded-lg border border-border bg-transparent p-1 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                    />
                  ) : null}
                </div>
                {bad ? <FieldError>{t('invalidColor')}</FieldError> : null}
              </Field>
            )
          })}
        </div>
        <Field className="content-start">
          <FieldLabel htmlFor="brand-logo_svg">
            {t('fields.logoSvg')}
          </FieldLabel>
          <Textarea
            id="brand-logo_svg"
            rows={6}
            aria-describedby="brand-logo-hint"
            className="font-mono text-sm"
            value={draft.logo_svg}
            onChange={(e) => set({ logo_svg: e.target.value })}
          />
          <p id="brand-logo-hint" className="text-xs text-muted-foreground">
            {t('logoHint')}
          </p>
        </Field>
      </div>
      <div className="flex flex-wrap items-center gap-2 px-4 py-3">
        <Button
          type="button"
          disabled={dirtyCount === 0 || invalid || update.isPending}
          onClick={() => save(draft)}
        >
          <SaveGlassIcon size="1.4em" />
          {update.isPending ? t('saving') : t('save')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={!modified || update.isPending}
          onClick={() => setConfirmReset(true)}
        >
          {t('reset')}
        </Button>
      </div>
      <div className="px-4 empty:hidden">
        <StickySaveBar
          dirtyCount={dirtyCount}
          saving={update.isPending}
          onSave={() => {
            if (!invalid) save(draft)
          }}
          onDiscard={() => setEdits(null)}
        />
      </div>
      <ConfirmDialog
        open={confirmReset}
        onOpenChange={setConfirmReset}
        title={t('resetConfirm.title')}
        description={t('resetConfirm.description')}
        confirmLabel={t('reset')}
        pending={update.isPending}
        onConfirm={() => save(EMPTY)}
      />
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
