import '@/styles/login-scene.css'
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useHasStockWordmark } from '../hooks/useHasStockWordmark'
import serverStack from '@/brand-assets/server-stack.svg'
import { useVisualEffects } from '../lib/visualEffects'
import { LoginAttribution } from './LoginAttribution'
import { SignedOutHeader } from './SignedOutHeader'
import { useStepMotion } from './signin/useStepMotion'

// Each signed-out route mounts its own shell, so the entrance is remembered here.
let entered = false
let drift = ''

export function LoginShell({
  title,
  children,
}: {
  title?: string
  children: ReactNode
}) {
  const effects = useVisualEffects()
  const stock = useHasStockWordmark()
  const [entrance] = useState(() => !entered)
  const [pattern] = useState(
    () =>
      import.meta.env.DEV &&
      new URLSearchParams(window.location.search).get('preview') === 'pattern',
  )
  useEffect(() => {
    entered = true
  }, [])
  const art = useRef<HTMLDivElement>(null)
  const { box, content } = useStepMotion(effects === 'full')
  // The next page's rack starts where this one was, so it does not jump.
  useLayoutEffect(() => {
    if (art.current) art.current.style.translate = drift
  }, [])
  return (
    <div
      onPointerMove={
        effects !== 'full'
          ? undefined
          : (event) => {
              if (event.pointerType !== 'mouse' || !art.current) return
              const x = event.clientX / window.innerWidth - 0.5
              const y = event.clientY / window.innerHeight - 0.5
              drift = `${x * 8}px ${y * 6}px`
              art.current.style.translate = drift
            }
      }
      data-entrance={entrance || undefined}
      data-effects={effects}
      data-backdrop={pattern ? 'pattern' : undefined}
      className="login-frame relative isolate flex overflow-x-clip min-h-dvh bg-card text-card-foreground dark:bg-black motion-safe:transition-colors motion-safe:duration-500"
    >
      {effects !== 'simple' && (
        <div aria-hidden="true" className="login-sky">
          <div className="login-horizon" />
        </div>
      )}
      <div
        data-effects={effects}
        className="login-surface relative flex min-w-0 flex-1 flex-col pt-[max(1rem,env(safe-area-inset-top))] pb-[env(safe-area-inset-bottom)]"
      >
        <SignedOutHeader title={title} />
        <main className="flex flex-1 items-center justify-center px-5 py-10 sm:px-8">
          <div
            ref={box}
            className="w-full max-w-md [&_form_input[data-slot=input]]:shadow-(--glinr-elev-1) [&_form_input[data-slot=input]]:h-11 [&_form_input[data-slot=input]]:rounded-lg [&_form_button[type=submit]:enabled]:shadow-(--glinr-elev-2) [&_form_button[type=submit]]:h-11 [&_form_button[type=submit]]:rounded-lg [&_form_button[type=submit]]:text-base [&_h1]:font-display [&_h1]:text-4xl [&_h1]:font-semibold [&_h1]:leading-[1.09] [&_h1]:text-balance [&_h1]:tracking-tight sm:[&_h1]:text-5xl"
          >
            <div ref={content} className="flex flex-col gap-6">
              {children}
            </div>
          </div>
        </main>
        <footer className="flex min-h-16 w-full shrink-0 items-center px-4 sm:px-10">
          <LoginAttribution />
        </footer>
      </div>
      {effects !== 'simple' && (
        <div
          aria-hidden="true"
          className="login-viewport pointer-events-none absolute inset-y-0 end-0 hidden w-1/2 overflow-hidden lg:block"
        >
          <div ref={art} className="login-art absolute inset-y-0">
            {['bottom', 'mid', stock ? 'stock' : 'plain'].map((layer) => (
              <img
                key={layer}
                alt=""
                loading={entrance ? 'lazy' : 'eager'}
                decoding={entrance ? 'async' : 'sync'}
                src={serverStack + '#' + layer}
                className="absolute inset-0 size-full object-contain scheme-light dark:scheme-dark"
              />
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

// ref: ecd912ef3eb4
