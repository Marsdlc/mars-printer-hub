import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/user', () => ({ getCurrentUser: vi.fn() }))

import { useLoginUserStore } from '@/stores/useLoginUserStore'
import { readViewCache, viewCacheKey, writeViewCache } from '@/utils/viewCache'

const login = (id: number) => useLoginUserStore.getState().setLoginUser({ id, username: `user-${id}` })

describe('viewCache', () => {
    beforeEach(() => useLoginUserStore.getState().resetLoginUser())

    it('separates queries and users', () => {
        login(1)
        const key = viewCacheKey('list', { page: 1 })
        writeViewCache(key, ['a'])

        expect(readViewCache(viewCacheKey('list', { page: 1 }))).toEqual(['a'])
        expect(readViewCache(viewCacheKey('list', { page: 2 }))).toBeUndefined()

        login(2)
        expect(readViewCache(viewCacheKey('list', { page: 1 }))).toBeUndefined()
    })

    it('is cleared on logout', () => {
        login(1)
        const key = viewCacheKey('list')
        writeViewCache(key, ['a'])
        useLoginUserStore.getState().resetLoginUser()
        expect(readViewCache(key)).toBeUndefined()
    })

    it('drops the oldest entries', () => {
        for (let i = 0; i <= 30; i++) writeViewCache(`key-${i}`, i)
        expect(readViewCache('key-0')).toBeUndefined()
        expect(readViewCache('key-30')).toBe(30)
    })
})
