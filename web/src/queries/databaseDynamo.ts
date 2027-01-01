import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { databaseKeys } from './databases'
import type {
  DynamoItemsResponse,
  DynamoReadParams,
  DynamoTablesResponse,
} from '../types/databaseDynamo'
import { apiRequest } from '@/lib/apiRequest'

const base = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/dynamo`

const keys = {
  all: (name: string) => [...databaseKeys.detail(name), 'dynamo'] as const,
  tables: (name: string) => [...keys.all(name), 'tables'] as const,
  read: (name: string, p: DynamoReadParams) =>
    [...keys.all(name), 'read', p] as const,
}

export function useDynamoTables(name: string) {
  return useQuery({
    queryKey: keys.tables(name),
    queryFn: ({ signal }) =>
      apiRequest<DynamoTablesResponse>(`${base(name)}/tables`, {
        signal,
        fallbackMessage: 'dynamodb',
      }),
    staleTime: 0,
  })
}

export function useDynamoRead(name: string, p: DynamoReadParams | null) {
  return useQuery({
    queryKey: p ? keys.read(name, p) : [...keys.all(name), 'read', 'idle'],
    queryFn: () => {
      const { op, ...body } = p as DynamoReadParams
      return apiRequest<DynamoItemsResponse>(`${base(name)}/${op}`, {
        method: 'POST',
        body: body,
        fallbackMessage: 'dynamodb',
      })
    },
    enabled: p !== null,
    staleTime: 0,
    retry: false,
    placeholderData: keepPreviousData,
  })
}
