import { useQueryClient } from '@tanstack/react-query'
import { attentionFeedKeys } from '@/queries/attentionFeed'

export function useRefreshFeed() {
  const queryClient = useQueryClient()
  return () => {
    void queryClient.invalidateQueries({ queryKey: attentionFeedKeys.all })
  }
}

// ref: 3e29b7b8be0f
