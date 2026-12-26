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
import { useTranslation } from 'react-i18next'
import { KeyValueEditor } from '@/components/json-editor'
import { validateModelMappingJson } from '../lib/model-mapping-validation'

type ModelMappingEditorProps = {
  value: string
  onChange: (value: string) => void
  disabled?: boolean
  sourceModelOptions?: string[]
  targetModelOptions?: string[]
}

export function ModelMappingEditor(props: ModelMappingEditorProps) {
  const { t } = useTranslation()
  return (
    <KeyValueEditor
      value={props.value}
      onChange={props.onChange}
      disabled={props.disabled}
      keyOptions={props.sourceModelOptions}
      valueOptions={props.targetModelOptions}
      keyLabel={t('Original Model')}
      valueLabel={t('Replacement Model')}
      keyPlaceholder='gpt-3.5-turbo'
      valuePlaceholder='gpt-3.5-turbo-0125'
      addLabel={t('Add Mapping')}
      deleteLabel={t('Delete mapping')}
      jsonPlaceholder={t('{"original-model": "replacement-model"}')}
      template={{ 'gpt-3.5-turbo': 'gpt-3.5-turbo-0125' }}
      emptyMessage={t(
        'No model mappings configured. Click "Add Mapping" to get started.'
      )}
      validateJson={(value) => {
        const { error } = validateModelMappingJson(value)
        return error ? t(error) : undefined
      }}
      duplicateError={(keys) =>
        t('Duplicate source model(s): {{models}}', { models: keys.join(', ') })
      }
    />
  )
}
