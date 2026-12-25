import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { BackupRecipe } from '../../types/backupProtection'
import { BackupRecipeDetails } from './BackupRecipeDetails'

/** Shows a template's recipe and copies it into the policy form; saving stays a separate step. */
export function BackupRecipeCard({
  recipe,
  onUse,
}: {
  recipe: BackupRecipe
  onUse: (recipe: BackupRecipe) => void
}) {
  const { t } = useTranslation('backups')
  const [used, setUsed] = useState(false)

  return (
    <section
      aria-label={t('recipe.title', { template: recipe.template_name })}
      className="space-y-3 rounded-lg border border-border p-3"
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 space-y-1">
          <h3 className="text-sm font-medium">
            {t('recipe.title', { template: recipe.template_name })}
          </h3>
          <p className="text-xs text-muted-foreground">
            {t('recipe.description')}
          </p>
        </div>
        {recipe.state === 'applied' ? (
          <Badge variant="success">{t('recipe.applied')}</Badge>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={recipe.state === 'no_access' || used}
            onClick={() => {
              onUse(recipe)
              setUsed(true)
            }}
          >
            {t('recipe.use')}
          </Button>
        )}
      </div>
      <BackupRecipeDetails recipe={recipe} />
      {recipe.state === 'no_access' ? (
        <p className="text-xs text-muted-foreground">{t('recipe.noAccess')}</p>
      ) : null}
      <p role="status" className="text-xs">
        {used ? t('recipe.used') : null}
      </p>
    </section>
  )
}

// ref: 90826f23b7fc
