import { useId, useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { cn } from '@/lib/utils'
import { normalizeDetectedLanguage } from '../../i18n/detect'
import { htmlLang } from '../../i18n/direction'
import { languageFlag } from '../../lib/languageFlags'
import { useAddonLanguages } from '../../hooks/useAddonLanguages'
import {
  isSupportedLanguage,
  resolveSupportedLanguage,
  supportedLanguages,
} from '../../lib/languages'
import { LanguageFlagIcon } from './LanguageFlagIcon'

export interface LanguageSelectProps {
  /** Language code, or '' for "follow the browser" when allowDefault is set. */
  value?: string
  onChange: (code: string) => void
  /** field is a labelled form control; compact is a globe plus code button for bars. */
  variant?: 'field' | 'compact'
  /** Adds a leading "Browser default" choice whose value is ''. */
  allowDefault?: boolean
  id?: string
  className?: string
  disabled?: boolean
  /** Optional slot for a flag in the compact variant; defaults to the neutral globe. */
  renderFlag?: (code: string) => ReactNode
}

/** LanguageSelect lists every supported language by its own name with its code, with its flag. The field is a themed select, because native options cannot show an image. */
export function LanguageSelect({
  value,
  onChange,
  variant = 'field',
  allowDefault = false,
  id,
  className,
  disabled,
  renderFlag,
}: LanguageSelectProps) {
  const { t, i18n } = useTranslation('common')
  const generatedId = useId()
  const selectId = id ?? generatedId
  const addonCodes = useAddonLanguages()
  const options = supportedLanguages(i18n)
  const active = value ?? resolveSupportedLanguage(i18n)
  const label = useMemo(
    () => options.find((o) => o.code === active)?.name ?? active,
    [options, active],
  )

  const list = (
    <>
      {allowDefault ? (
        <option value="">{t('language.browserDefault')}</option>
      ) : null}
      {options.map((o) => (
        <option key={o.code} value={o.code} lang={o.code}>
          {o.name} ({o.code})
          {addonCodes.has(o.code) ? ` · ${t('language.addon')}` : ''}
        </option>
      ))}
    </>
  )

  if (variant === 'compact') {
    return (
      <div
        className={cn(
          'relative inline-flex h-9 min-w-14 items-center justify-center gap-1.5 rounded-full border border-border bg-background px-2.5 text-sm text-foreground focus-within:ring-2 focus-within:ring-ring max-sm:h-10',
          disabled && 'opacity-50',
          className,
        )}
      >
        {renderFlag?.(active) ?? (
          <GlobeGlassIcon size="1.4em" aria-hidden="true" />
        )}
        <span aria-hidden="true" className="font-medium uppercase tabular-nums">
          {active === '' ? resolveSupportedLanguage(i18n) : active}
        </span>
        <NativeSelect
          id={selectId}
          aria-label={t('language.change', { language: label })}
          title={t('language.change', { language: label })}
          value={active}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value)}
          className="absolute inset-0 h-full w-full cursor-pointer appearance-none rounded-full border-0 bg-transparent opacity-0 focus-visible:ring-0"
        >
          {list}
        </NativeSelect>
      </div>
    )
  }

  // Follows the browser, so it shows the flag that choice leads to.
  const detected = normalizeDetectedLanguage(navigator.language)
  const flagCode = (code: string) =>
    code !== '' ? code : isSupportedLanguage(i18n, detected) ? detected : 'en'
  const nameOf = (code: string) =>
    languageFlag(code)?.native ??
    options.find((o) => o.code === code)?.name ??
    code
  const triggerText = (code: string) =>
    code === '' ? t('language.browserDefault') : nameOf(code)

  return (
    <Select
      value={active}
      disabled={disabled}
      onValueChange={(v) => {
        if (typeof v === 'string') onChange(v)
      }}
    >
      <SelectTrigger id={selectId} className={cn('w-full', className)}>
        <SelectValue>
          {(code: string) => (
            <>
              <LanguageFlagIcon code={flagCode(code)} />
              <span className="truncate">
                <ClipReveal text={triggerText(code)} />
                {triggerText(code)}
              </span>
            </>
          )}
        </SelectValue>
      </SelectTrigger>
      <SelectContent align="end" className="max-h-80">
        {allowDefault ? (
          <SelectItem value="">
            <LanguageOptionBody
              code={flagCode('')}
              name={t('language.browserDefault')}
              detail={nameOf(flagCode(''))}
            />
          </SelectItem>
        ) : null}
        {options.map((o) => (
          <SelectItem key={o.code} value={o.code} lang={htmlLang(o.code)}>
            <LanguageOptionBody
              code={o.code}
              name={nameOf(o.code)}
              detail={`${languageFlag(o.code)?.english ?? o.code}${
                addonCodes.has(o.code) ? ` · ${t('language.addon')}` : ''
              }`}
            />
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function LanguageOptionBody({
  code,
  name,
  detail,
}: {
  code: string
  name: string
  detail: string
}) {
  return (
    <span className="flex items-center gap-2.5">
      <LanguageFlagIcon code={code} />
      <span className="flex flex-col leading-tight">
        <span>{name}</span>
        <span className="text-xs text-muted-foreground">{detail}</span>
      </span>
    </span>
  )
}
