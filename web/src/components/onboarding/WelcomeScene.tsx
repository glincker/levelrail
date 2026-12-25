import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useBrand } from '@/hooks/useBrand'
import { BrandMarkGlyph } from '../BrandMarkGlyph'

/** WelcomeScene opens a new server: the mark lands tier by tier over the bare field. Start works from the first frame. */
export function WelcomeScene({ onStart }: { onStart: () => void }) {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  return (
    <section
      aria-labelledby="onboarding-welcome"
      className="onboarding-welcome absolute inset-0 z-10 flex flex-col items-center justify-center gap-8 px-6 text-center"
    >
      <span
        aria-hidden="true"
        className="onboarding-mark flex size-44 items-center justify-center text-8xl font-semibold sm:size-56"
      >
        <BrandMarkGlyph svgWrapperClassName="block size-full [&_svg]:size-full [&_svg]:overflow-visible" />
      </span>
      <div className="onboarding-welcome-text space-y-3">
        <h2
          id="onboarding-welcome"
          className="text-4xl font-semibold tracking-tight text-balance sm:text-5xl"
        >
          {t('welcome.title', { name: brand.ShortName || brand.Name })}
        </h2>
        <p className="text-lg text-pretty">{t('welcome.line')}</p>
      </div>
      <Button
        type="button"
        size="lg"
        autoFocus
        className="onboarding-welcome-start"
        onClick={onStart}
      >
        {t('welcome.start')}
        <ArrowRightGlassIcon aria-hidden="true" />
      </Button>
    </section>
  )
}

// ref: e6dd5ac8f393
