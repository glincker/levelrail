import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import type { AccessIdp, AccessRule } from '../../../queries/cloudflareAccess'
import { accessChipClass, emailDomainValid, emailValid } from './accessModel'

function ChipsInput({
  label,
  placeholder,
  values,
  valid,
  invalidText,
  onChange,
}: Readonly<{
  label: string
  placeholder: string
  values: string[]
  valid: (v: string) => boolean
  invalidText: string
  onChange: (next: string[]) => void
}>) {
  const [draft, setDraft] = useState('')
  const [bad, setBad] = useState(false)
  // Enter, comma and blur all commit, so a typed value is never silently lost.
  const commit = () => {
    const v = draft.trim().toLowerCase().replace(/,$/, '')
    if (!v) return
    if (!valid(v)) {
      setBad(true)
      return
    }
    setBad(false)
    setDraft('')
    if (!values.includes(v)) onChange([...values, v])
  }
  return (
    <div className="grid gap-1">
      <label className="grid gap-1 text-sm">
        {label}
        <Input
          value={draft}
          placeholder={placeholder}
          autoComplete="off"
          spellCheck={false}
          aria-invalid={bad}
          onChange={(e) => {
            setDraft(e.target.value)
            setBad(false)
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ',') {
              e.preventDefault()
              commit()
            }
          }}
          onBlur={commit}
        />
      </label>
      {bad ? <p className="text-xs text-destructive">{invalidText}</p> : null}
      {values.length > 0 ? (
        <ul className="flex flex-wrap gap-1.5">
          {values.map((v) => (
            <li key={v}>
              <button
                type="button"
                className={accessChipClass(true)}
                aria-label={`${label}: ${v}`}
                onClick={() => onChange(values.filter((x) => x !== v))}
              >
                {v}
                <span aria-hidden="true" className="ml-1.5 opacity-70">
                  x
                </span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

// At least one entry is required by the server; the parent reads ruleCount for that.
export function AccessRuleEditor({
  rule,
  idps,
  onChange,
}: Readonly<{
  rule: AccessRule
  idps: AccessIdp[]
  onChange: (next: AccessRule) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const toggleIdp = (id: string) =>
    onChange({
      ...rule,
      idp_ids: rule.idp_ids.includes(id)
        ? rule.idp_ids.filter((x) => x !== id)
        : [...rule.idp_ids, id],
    })
  return (
    <fieldset className="grid gap-3">
      <legend className="text-sm">{t('access.ruleLabel')}</legend>
      <ChipsInput
        label={t('access.emails')}
        placeholder={t('access.emailsPlaceholder')}
        values={rule.emails}
        valid={emailValid}
        invalidText={t('access.emailInvalid')}
        onChange={(emails) => onChange({ ...rule, emails })}
      />
      <ChipsInput
        label={t('access.domains')}
        placeholder={t('access.domainsPlaceholder')}
        values={rule.email_domains}
        valid={emailDomainValid}
        invalidText={t('access.domainInvalid')}
        onChange={(email_domains) => onChange({ ...rule, email_domains })}
      />
      {idps.length > 0 ? (
        <div
          role="group"
          aria-label={t('access.idps')}
          className="flex flex-wrap items-center gap-1.5"
        >
          <span className="text-sm">{t('access.idps')}</span>
          {idps.map((i) => (
            <button
              key={i.id}
              type="button"
              aria-pressed={rule.idp_ids.includes(i.id)}
              className={accessChipClass(rule.idp_ids.includes(i.id))}
              onClick={() => toggleIdp(i.id)}
            >
              {i.name}
            </button>
          ))}
        </div>
      ) : null}
    </fieldset>
  )
}

// ref: ec8c84330578
