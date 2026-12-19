import api from './api'
import type {
  TokenCreateRequest,
  TokenCreateResponse,
  TokenListItem,
  TokenUpdateRequest,
} from '@/types'

export const tokenApi = {
  create: (data: TokenCreateRequest) =>
    api.post<TokenCreateResponse>('/v1/tokens', data),
  list: () =>
    api.get<TokenListItem[]>('/v1/tokens'),
  revoke: (tokenId: string) =>
    api.delete(`/v1/tokens/${tokenId}`),
  revokeExpired: () =>
    api.delete<{ revoked_count: number }>('/v1/tokens/expired'),
  update: (tokenId: string, data: TokenUpdateRequest) =>
    api.patch<TokenListItem>(`/v1/tokens/${tokenId}`, data),
  updateDescription: (tokenId: string, description: string) =>
    api.patch<TokenListItem>(`/v1/tokens/${tokenId}`, { description }),
}
