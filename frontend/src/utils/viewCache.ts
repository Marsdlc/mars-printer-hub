import { useLoginUserStore } from '@/stores/useLoginUserStore'

const MAX_ENTRIES = 30

// 只保存在内存中，刷新页面后失效
const entries = new Map<string, unknown>()

/** 生成缓存键。包含用户 ID，换账号后不会读到上一个用户的数据 */
export function viewCacheKey(scope: string, query?: unknown) {
    return JSON.stringify([useLoginUserStore.getState().loginUser.id ?? null, scope, query ?? null])
}

/** 读取页面上次显示的数据，用于返回页面时先显示内容，再在后台刷新 */
export function readViewCache<T>(key: string): T | undefined {
    return entries.get(key) as T | undefined
}

export function writeViewCache<T>(key: string, value: T) {
    // 重新插入以更新顺序，超出上限时淘汰最久没有写入的
    entries.delete(key)
    entries.set(key, value)
    if (entries.size > MAX_ENTRIES) {
        entries.delete(entries.keys().next().value!)
    }
}

export function clearViewCache() {
    entries.clear()
}

useLoginUserStore.subscribe((state) => {
    if (!state.isLoggedIn) clearViewCache()
})
