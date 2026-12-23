import { copyText } from '@/lib/clipboard'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type { ItemState } from '../../lib/domainDetailChecks'
import './domainDetail.css'

const COPIED_MS = Number(import.meta.env.VITE_DOMAIN_COPIED_MS || 1500)

// Shape plus word, so status never relies on colour alone.
export function StateDot({ state }: Readonly<{ state: ItemState }>) {
  return <span aria-hidden="true" data-state={state} className="dd-dot" />
}

export function DetailCard({
  id,
  title,
  action,
  children,
}: Readonly<{
  id: string
  title: string
  action?: ReactNode
  children: ReactNode
}>) {
  return (
    <section aria-labelledby={`dd-${id}`} className="dd-card">
      <div className="dd-card-head">
        <h2 id={`dd-${id}`} className="dd-card-title">
          {title}
        </h2>
        {action}
      </div>
      {children}
    </section>
  )
}

export function Row({
  label,
  children,
}: Readonly<{ label: string; children: ReactNode }>) {
  return (
    <div className="dd-row">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  )
}

// Truncated mono value: the full text shows in a tooltip and copies in one click.
export function CopyValue({ value }: Readonly<{ value: string }>) {
  const { t } = useTranslation('domainDetail')
  const [done, setDone] = useState(false)
  const copy = () => {
    void copyText(value, () => {
      setDone(true)
      window.setTimeout(() => setDone(false), COPIED_MS)
    })
  }
  return (
    <span className="dd-copy">
      <Tooltip>
        <TooltipTrigger
          render={
            <span className="dd-mono" tabIndex={0}>
              {value}
            </span>
          }
        />
        <TooltipContent className="break-all">{value}</TooltipContent>
      </Tooltip>
      <button
        type="button"
        className="dd-icon-btn"
        aria-label={t('dns.copy', { value })}
        onClick={copy}
      >
        {done ? <CheckGlassIcon /> : <CopyGlassIcon />}
      </button>
      <span role="status" className="sr-only">
        {done ? t('dns.copied') : ''}
      </span>
    </span>
  )
}

// ref: 3ab3830b2e01
