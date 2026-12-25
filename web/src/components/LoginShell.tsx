import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { useVisualEffects } from '../lib/visualEffects'
import { LoginAttribution } from './LoginAttribution'
import { SignedOutHeader } from './SignedOutHeader'

/** LoginShell is the light card for every return visit: no pictures, no motion, nothing of the first run. */
export function LoginShell({
  title,
  children,
}: {
  title?: string
  children: ReactNode
}) {
  const effects = useVisualEffects()
  return (
    <div
      className={cn(
        'flex min-h-dvh flex-col bg-background pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]',
        effects !== 'simple' &&
          'bg-[radial-gradient(70%_60%_at_85%_0%,color-mix(in_oklab,var(--glinr-accent-solid)_26%,transparent),transparent),radial-gradient(60%_60%_at_5%_100%,color-mix(in_oklab,var(--glinr-accent-solid)_18%,transparent),transparent)]',
      )}
    >
      <SignedOutHeader title={title} />
      <main className="flex flex-1 items-center justify-center px-3 py-4">
        <div className="flex w-full max-w-lg flex-col gap-4 rounded-3xl bg-card px-5 py-7 text-card-foreground shadow-(--glinr-elev-4) sm:px-9 sm:py-9">
          {children}
        </div>
      </main>
      <footer className="flex min-h-9 shrink-0 items-center px-4 sm:px-6">
        <LoginAttribution />
      </footer>
    </div>
  )
}

// ref: ecd912ef3eb4
