import type { ReactNode } from 'react'
import { FormSection } from '@/components/ui/form-section'

interface SSOBlockProps {
  title: ReactNode
  description?: ReactNode
  error?: ReactNode
  /** Inside a settings section the section already shows the title. */
  embedded?: boolean
  children: ReactNode
}

/** One SSO group that is either a standalone form section or the body of a settings section. */
export function SSOBlock({
  title,
  description,
  error,
  embedded = false,
  children,
}: SSOBlockProps) {
  if (!embedded) {
    return (
      <FormSection title={title} description={description} error={error}>
        {children}
      </FormSection>
    )
  }
  return (
    <div className="space-y-4 p-4">
      {children}
      {error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {error}
        </p>
      ) : null}
    </div>
  )
}

// ref: 5ddaaedebde8
