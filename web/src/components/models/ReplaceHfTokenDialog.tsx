import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useSetModelHfToken } from '../../queries/models'

export function ReplaceHfTokenDialog({
  modelName,
}: Readonly<{ modelName: string }>) {
  const { t } = useTranslation('models')
  const [open, setOpen] = useState(false)
  const [token, setToken] = useState('')
  const save = useSetModelHfToken(modelName)

  // Closing drops the typed value and the mutation that still holds it.
  function close() {
    setOpen(false)
    setToken('')
    save.reset()
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('hfTokenReplace.open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={(next) => {
          if (!next) close()
        }}
        size="sm"
        title={t('hfTokenReplace.title')}
        subtitle={t('hfTokenReplace.restarts')}
        focusBody
      >
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            const value = token.trim()
            if (value === '') return
            save.mutate(value, {
              onSuccess: () => {
                close()
                toast.add({
                  title: t('hfTokenReplace.saved'),
                  type: 'success',
                })
              },
            })
          }}
        >
          <Label htmlFor="replace-hf-token">{t('hfTokenReplace.label')}</Label>
          <Input
            id="replace-hf-token"
            type="password"
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
            value={token}
            onChange={(e) => {
              setToken(e.target.value)
            }}
          />
          {save.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {save.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={close}>
              {t('hfTokenReplace.cancel')}
            </Button>
            <Button
              type="submit"
              writeAction
              disabled={token.trim() === '' || save.isPending}
            >
              {t('hfTokenReplace.submit')}
            </Button>
          </ModalFooter>
        </form>
      </ModalShell>
    </>
  )
}

// ref: 5d4195dbf003
