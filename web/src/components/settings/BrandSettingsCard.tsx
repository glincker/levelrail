import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PaletteGlassIcon, SaveGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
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

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <PaletteGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {update.error ? (
          <Alert variant="destructive">
            <AlertDescription>{update.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <div className="grid gap-4 sm:grid-cols-2">
          {TEXT_FIELDS.map((k) => (
            <Field key={k}>
              <FieldLabel htmlFor={`brand-${k}`}>{labels[k]}</FieldLabel>
              <Input
                id={`brand-${k}`}
                value={draft[k]}
                onChange={(e) => set({ [k]: e.target.value })}
                placeholder={base[k]}
              />
            </Field>
          ))}
          {COLOR_FIELDS.map((k) => (
            <Field key={k}>
              <FieldLabel htmlFor={`brand-${k}`}>{labels[k]}</FieldLabel>
              <Input
                id={`brand-${k}`}
                value={draft[k]}
                onChange={(e) => set({ [k]: e.target.value })}
                placeholder={base[k]}
                aria-invalid={colorInvalid(draft[k])}
                className="sm:max-w-40"
              />
              {colorInvalid(draft[k]) ? (
                <FieldError>{t('invalidColor')}</FieldError>
              ) : null}
            </Field>
          ))}
        </div>
        <Field>
          <FieldLabel htmlFor="brand-logo_svg">
            {t('fields.logoSvg')}
          </FieldLabel>
          <Textarea
            id="brand-logo_svg"
            rows={4}
            className="font-mono text-xs"
            value={draft.logo_svg}
            onChange={(e) => set({ logo_svg: e.target.value })}
          />
          <FieldDescription>{t('logoHint')}</FieldDescription>
        </Field>
        <div className="flex flex-wrap gap-2">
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
      </CardContent>
    </Card>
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
