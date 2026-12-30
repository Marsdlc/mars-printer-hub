import {create} from 'zustand'
import {toast as message} from 'sonner'
import {useLoginUserStore} from '@/stores/useLoginUserStore'
import type {SseMessage} from '@/types/sse'

// 连接被服务器拒绝时浏览器不会自动重连，按这个间隔重试
const RETRY_BASE_MS = 5000
const RETRY_MAX_MS = 60000

const getDefaultSseUrl = () => {
    const protocol = window.location.protocol
    const host = window.location.host
    return `${protocol}//${host}/api/sse/connect`
}

/** 参数为空表示可能错过了更新，需要刷新全部数据 */
type DataUpdateCallback = (deviceId?: string) => void

interface SseStore {
    isConnected: boolean
    eventSource: EventSource | null
    onDataUpdateMap: Map<string, DataUpdateCallback>

    init: () => void
    disconnect: () => void
    subscribe: (key: string, callback: DataUpdateCallback) => void
    unsubscribe: (key: string) => void
}

export const useSseStore = create<SseStore>((set, get) => {
    let retryTimer: ReturnType<typeof setTimeout> | undefined
    let retryCount = 0
    let missedUpdates = false

    const canConnect = () => {
        const {isLoggedIn, loginUser} = useLoginUserStore.getState()
        return isLoggedIn && loginUser.isIntranet === true && document.visibilityState === 'visible'
    }

    const notifySubscribers = (deviceId?: string) => {
        get().onDataUpdateMap.forEach(callback => callback(deviceId))
    }

    const handleMessage = (msg: SseMessage) => {
        const type = String(msg.type || '').toLowerCase()

        if (type === 'system' && msg.action === 'heartbeat') {
            return
        }

        if (type === 'notification' && msg.action === 'device_update') {
            notifySubscribers(msg.data?.deviceId)
            return
        }

        if (type === 'notification' && msg.action === 'notification' && msg.data) {
            const {content, type: level} = msg.data
            if (!content) return

            switch (level) {
                case 'success':
                    message.success(content)
                    break
                case 'warning':
                    message.warning(content)
                    break
                case 'error':
                    message.error(content)
                    break
                default:
                    message.info(content)
            }
        }
    }

    return {
        isConnected: false,
        eventSource: null,
        onDataUpdateMap: new Map(),

        subscribe: (key, callback) => {
            get().onDataUpdateMap.set(key, callback)
            get().init()
        },

        unsubscribe: (key) => {
            get().onDataUpdateMap.delete(key)
        },

        init: () => {
            if (get().eventSource || !canConnect()) return
            clearTimeout(retryTimer)

            const eventSource = new EventSource(getDefaultSseUrl(), {
                withCredentials: true,
            })
            set({eventSource})

            eventSource.onopen = () => {
                retryCount = 0
                set({isConnected: true})
                if (missedUpdates) {
                    missedUpdates = false
                    notifySubscribers()
                }
            }

            eventSource.addEventListener('message', (event) => {
                try {
                    const messageData: SseMessage = JSON.parse(event.data)
                    handleMessage(messageData)
                } catch (error) {
                    console.error('解析SSE消息失败:', error)
                }
            })

            eventSource.onerror = () => {
                missedUpdates = true
                set({isConnected: false})

                if (eventSource.readyState === EventSource.CLOSED) {
                    set({eventSource: null})
                    retryTimer = setTimeout(() => get().init(), Math.min(RETRY_BASE_MS * 2 ** retryCount, RETRY_MAX_MS))
                    retryCount += 1
                }
            }
        },

        disconnect: () => {
            clearTimeout(retryTimer)
            retryCount = 0
            get().eventSource?.close()
            set({eventSource: null, isConnected: false})
        },
    }
})

if (typeof document !== 'undefined') {
    // 手机锁屏或切到后台后，连接可能已经断开但浏览器没有察觉，因此主动断开，回到前台时重连并刷新
    document.addEventListener('visibilitychange', () => {
        const {init, disconnect, onDataUpdateMap} = useSseStore.getState()
        if (document.visibilityState !== 'visible') {
            disconnect()
            return
        }
        if (onDataUpdateMap.size === 0) return
        init()
        onDataUpdateMap.forEach(callback => callback())
    })
}

// 退出登录后断开，避免换账号后仍使用上一个用户的连接
useLoginUserStore.subscribe((state) => {
    if (!state.isLoggedIn) useSseStore.getState().disconnect()
})
