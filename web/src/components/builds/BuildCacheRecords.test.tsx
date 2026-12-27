import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import buildCenterEn from '../../locales/en/buildCenter.json'
import { BuildCacheRecords } from './BuildCacheRecords'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['buildCenter'],
  defaultNS: 'buildCenter',
  resources: { en: { buildCenter: buildCenterEn } },
  interpolation: { escapeValue: false },
})

const record = (i: number) => ({
  id: `r${i}`,
  type: 'regular',
  description: `step ${i}`,
  size_bytes: 1000 - i,
  in_use: false,
  usage_count: 1,
})

describe('BuildCacheRecords', () => {
  it('shows only the ten largest entries', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <BuildCacheRecords
          records={Array.from({ length: 12 }, (_, i) => record(i))}
        />
      </I18nextProvider>,
    )

    expect(screen.getAllByRole('listitem')).toHaveLength(10)
  })
})
