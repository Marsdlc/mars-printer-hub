/**
 * 合并频繁的刷新请求：同一时间只执行一次，两次之间至少间隔 interval 毫秒。
 * 执行期间或间隔内收到的请求会在之后补一次，保证最终显示的是最新数据。
 */
export function createRefresher(task: () => Promise<unknown>, interval: number) {
    let busy = false
    let pending = false
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined

    const run = async () => {
        busy = true
        pending = false
        try {
            await task()
        } catch (error) {
            console.error('后台刷新失败:', error)
        }
        if (stopped) return
        timer = setTimeout(() => {
            busy = false
            if (pending) void run()
        }, interval)
    }

    return {
        request: () => {
            if (stopped) return
            pending = true
            if (!busy) void run()
        },
        stop: () => {
            stopped = true
            clearTimeout(timer)
        },
    }
}
