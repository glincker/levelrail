import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { useCustomTemplates } from '../queries/customTemplates'
import type { ServiceTemplateListItem } from '../queries/serviceTemplates'

// Synthetic category for operator-defined templates; never a real catalog value.
const YOUR_TEMPLATES_CATEGORY = 'Your templates'

/** Saved templates shaped as catalog entries, so every picker lists them. */
export function useCustomTemplateItems(): ServiceTemplateListItem[] {
  const { t } = useTranslation('templates')
  const { data } = useCustomTemplates()
  return useMemo(
    () =>
      (Array.isArray(data) ? data : []).map((tpl) => ({
        id: tpl.id,
        name: tpl.name,
        slogan:
          tpl.description ||
          t('marketplace.savedFrom', { app: tpl.source_app || tpl.name }),
        category: YOUR_TEMPLATES_CATEGORY,
        documentation_url: '',
        requires_configuration: tpl.requires_configuration,
      })),
    [data, t],
  )
}

// ref: a3a37f2567f2
