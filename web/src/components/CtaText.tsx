import { useTranslation } from 'react-i18next'
import { HelpLink } from '@/components/HelpLink'

export function CtaText({ id }: { id: string }) {
  const { t } = useTranslation('fixit')
  return <>{t(`cta.${id}`)}</>
}

// HelpLink takes a plain string label, so it has to be translated here.
export function CtaHelpLink({ path, id }: { path: string; id: string }) {
  const { t } = useTranslation('fixit')
  return <HelpLink path={path} label={t(`cta.${id}`)} variant="inline" />
}

// ref: 2792b3af07e1
