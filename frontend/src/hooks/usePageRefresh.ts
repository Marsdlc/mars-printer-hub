import { useEffect, useRef } from 'react'

type Refresh = () => Promise<unknown>

// 当前页面的刷新方法，供布局中的下拉刷新调用
let currentRefresh: Refresh | null = null

export function getPageRefresh() {
    return currentRefresh
}

/** 注册页面的刷新方法，手机上下拉时执行。没有注册的页面不响应下拉 */
export function usePageRefresh(refresh: Refresh) {
    const refreshRef = useRef(refresh)

    useEffect(() => {
        refreshRef.current = refresh
    })

    useEffect(() => {
        const run = () => refreshRef.current()
        currentRefresh = run
        return () => {
            // 切换页面时，新页面可能已经先注册
            if (currentRefresh === run) currentRefresh = null
        }
    }, [])
}
