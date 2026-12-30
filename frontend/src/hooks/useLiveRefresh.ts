import { useEffect, useRef } from 'react'
import { useSseStore } from '@/stores/useSseStore'
import { createRefresher } from '@/utils/refresher'

interface LiveRefreshOptions {
    /** 两次刷新的最小间隔（毫秒） */
    interval?: number
    /** 只关心某些设备时，返回 false 忽略其他设备的更新 */
    accepts?: (deviceId: string) => boolean
}

/** 设备状态变化、页面回到前台或断线重连后，在后台刷新数据 */
export function useLiveRefresh(
    key: string,
    refresh: () => Promise<unknown>,
    { interval = 0, accepts }: LiveRefreshOptions = {},
) {
    const refreshRef = useRef(refresh)
    const acceptsRef = useRef(accepts)

    useEffect(() => {
        refreshRef.current = refresh
        acceptsRef.current = accepts
    })

    useEffect(() => {
        const refresher = createRefresher(() => refreshRef.current(), interval)
        const { subscribe, unsubscribe } = useSseStore.getState()

        subscribe(key, (deviceId) => {
            if (deviceId && acceptsRef.current && !acceptsRef.current(deviceId)) return
            refresher.request()
        })

        return () => {
            unsubscribe(key)
            refresher.stop()
        }
    }, [interval, key])
}
