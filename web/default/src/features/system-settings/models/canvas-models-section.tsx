import { useQuery } from '@tanstack/react-query'
/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { CanvasCapability } from '@/features/canvas/capability'
import { getPricing } from '@/features/pricing/api'

import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import {
  capabilityLabelKey,
  moveCanvasModelEntry,
  parseCanvasModelEntries,
  serializeCanvasModelEntries,
  type CanvasModelEntry,
} from '../maintenance/canvas-models'

const CAPABILITY_OPTIONS: Array<CanvasCapability | ''> = [
  '',
  'text',
  'image',
  'video',
  'audio',
]

type CanvasModelsSectionProps = {
  value: string
}

/**
 * 画布模型清单：管理员挑出画布上可选的模型、给它们排顺序、必要时改模型所属的创作类型。
 *
 * 只列模型广场在售的模型 —— 广场上没有的模型画布也不该出现，所以「添加」的下拉里就没有。
 */
export function CanvasModelsSection({ value }: CanvasModelsSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [entries, setEntries] = useState<CanvasModelEntry[]>(() =>
    parseCanvasModelEntries(value)
  )
  const [keyword, setKeyword] = useState('')

  useEffect(() => {
    setEntries(parseCanvasModelEntries(value))
  }, [value])

  const { data: pricing } = useQuery({
    queryKey: ['pricing-catalog'],
    queryFn: getPricing,
    staleTime: 300_000,
  })

  const availableModels = useMemo(() => {
    const list = pricing?.data ?? []
    return list
      .map((item) => item.model_name)
      .filter((name): name is string => Boolean(name))
      .sort((left, right) => left.localeCompare(right))
  }, [pricing])

  const selected = useMemo(
    () => new Set(entries.map((entry) => entry.model)),
    [entries]
  )

  const addableModels = useMemo(() => {
    const word = keyword.trim().toLowerCase()
    return availableModels.filter(
      (name) =>
        !selected.has(name) && (!word || name.toLowerCase().includes(word))
    )
  }, [availableModels, keyword, selected])

  const addModel = (model: string) => {
    setEntries((current) =>
      current.some((entry) => entry.model === model)
        ? current
        : [...current, { model, capability: '' }]
    )
    setKeyword('')
  }

  const serialized = serializeCanvasModelEntries(entries)
  const dirty =
    serialized !== serializeCanvasModelEntries(parseCanvasModelEntries(value))

  const save = async () => {
    await updateOption.mutateAsync({ key: 'canvas_models', value: serialized })
  }

  return (
    <SettingsSection title={t('Canvas models')}>
      <SettingsPageFormActions
        onSave={save}
        isSaving={updateOption.isPending}
        saveLabel={t('Save canvas models')}
        isSaveDisabled={!dirty}
      />

      <p className='text-muted-foreground text-sm'>
        {t(
          'Only the models listed here appear in the infinite canvas, in this order. Models missing from the model square cannot be added.'
        )}
      </p>

      <div className='space-y-3'>
        {entries.length === 0 ? (
          <p className='text-muted-foreground rounded-lg border border-dashed p-4 text-sm'>
            {t(
              'No model selected yet. The canvas falls back to every model the user keys can reach.'
            )}
          </p>
        ) : (
          <ul className='space-y-2'>
            {entries.map((entry, index) => (
              <li
                key={entry.model}
                className='flex flex-wrap items-center gap-2 rounded-lg border p-2'
              >
                <span className='text-muted-foreground w-6 text-center text-sm tabular-nums'>
                  {index + 1}
                </span>
                <span className='min-w-0 flex-1 truncate font-mono text-sm'>
                  {entry.model}
                </span>
                <select
                  aria-label={t('Creation type')}
                  className='border-input bg-background h-8 rounded-md border px-2 text-sm'
                  value={entry.capability}
                  onChange={(event) => {
                    const capability = event.target.value as
                      | CanvasCapability
                      | ''
                    setEntries((current) =>
                      current.map((item, position) =>
                        position === index ? { ...item, capability } : item
                      )
                    )
                  }}
                >
                  {CAPABILITY_OPTIONS.map((capability) => (
                    <option key={capability || 'auto'} value={capability}>
                      {t(capabilityLabelKey(capability))}
                    </option>
                  ))}
                </select>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={index === 0}
                  onClick={() =>
                    setEntries((current) =>
                      moveCanvasModelEntry(current, index, index - 1)
                    )
                  }
                >
                  {t('Move up')}
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={index === entries.length - 1}
                  onClick={() =>
                    setEntries((current) =>
                      moveCanvasModelEntry(current, index, index + 1)
                    )
                  }
                >
                  {t('Move down')}
                </Button>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  onClick={() =>
                    setEntries((current) =>
                      current.filter((_, position) => position !== index)
                    )
                  }
                >
                  {t('Remove')}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className='space-y-2'>
        <Input
          value={keyword}
          onChange={(event) => setKeyword(event.target.value)}
          placeholder={t('Search models on sale')}
          aria-label={t('Search models on sale')}
        />
        {addableModels.length === 0 ? (
          <p className='text-muted-foreground text-xs'>
            {t('No more models on sale to add.')}
          </p>
        ) : (
          <ul className='thin-scrollbar max-h-56 space-y-1 overflow-y-auto rounded-lg border p-1'>
            {addableModels.slice(0, 200).map((model) => (
              <li key={model}>
                <button
                  type='button'
                  className='hover:bg-muted w-full truncate rounded-md px-2 py-1.5 text-left font-mono text-sm'
                  onClick={() => addModel(model)}
                >
                  {model}
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </SettingsSection>
  )
}
