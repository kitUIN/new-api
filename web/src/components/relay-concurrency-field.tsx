import { useFormContext } from 'react-hook-form'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { maxConcurrency } from '@/lib/relay-concurrency'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

type Scope = 'user' | 'channel'

export function RelayConcurrencyField({
  scope,
  id,
}: {
  scope: Scope
  id?: number
}) {
  const { t } = useTranslation()
  const { control } = useFormContext<{ concurrency_limit: number | null }>()
  const { data: inherited } = useQuery({
    queryKey: ['relay-concurrency', scope, id],
    queryFn: async () => {
      const response = await api.get<{ data: Record<Scope, number> }>(
        '/api/relay-concurrency/inherited',
        { params: { [`${scope}_id`]: id } }
      )
      return response.data.data[scope]
    },
  })

  return (
    <FormField
      control={control}
      name='concurrency_limit'
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t('concurrency.limit')}</FormLabel>
          <FormControl>
            <Input
              {...field}
              type='number'
              min={0}
              max={maxConcurrency}
              step={1}
              value={field.value ?? ''}
              placeholder={
                inherited == null
                  ? ''
                  : t('concurrency.inherited', { limit: inherited })
              }
              onChange={({ target }) =>
                field.onChange(
                  target.value === '' ? null : target.valueAsNumber
                )
              }
            />
          </FormControl>
          <FormDescription>
            {scope === 'user'
              ? t('concurrency.userHint')
              : t('concurrency.channelHint')}
          </FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}
