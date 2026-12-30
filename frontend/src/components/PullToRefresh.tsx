import { useEffect, useRef, useState, type RefObject } from 'react'
import { ArrowDown, Check, Loader2 } from 'lucide-react'
import { getPageRefresh } from '@/hooks/usePageRefresh'
import { cn } from '@/lib/utils'
import { isInstalledApp } from '@/utils/pwaInstall'

/** 松手后会刷新的下拉距离 */
const THRESHOLD = 64
const MAX_PULL = 96
const FADE_MS = 200
// 局域网内请求几十毫秒就返回，至少转这么久才看得出刷新过
const MIN_SPIN_MS = 600
const DONE_MS = 800

type Phase = 'idle' | 'pulling' | 'ready' | 'refreshing' | 'done'

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))

function isInsideScrolledArea(target: Element, root: Element) {
    for (let element: Element | null = target; element && element !== root; element = element.parentElement) {
        if (element.scrollTop > 0) return true
    }
    return false
}

/**
 * 下拉刷新当前页面的数据。
 * 只在添加到主屏幕后启用：浏览器标签页自带下拉刷新，同时启用会冲突。
 */
export default function PullToRefresh({ containerRef }: { containerRef: RefObject<HTMLElement | null> }) {
    const indicatorRef = useRef<HTMLDivElement>(null)
    const [phase, setPhase] = useState<Phase>('idle')

    useEffect(() => {
        const container = containerRef.current
        const indicator = indicatorRef.current
        if (!container || !indicator || !isInstalledApp()) return

        // 关闭 Android 安装版自带的整页刷新
        const root = document.documentElement
        root.style.overscrollBehaviorY = 'contain'

        let start: { x: number; y: number } | null = null
        let pulling = false
        let refreshing = false
        let disposed = false
        let distance = 0
        let idleTimer: ReturnType<typeof setTimeout> | undefined

        const move = (next: number, animated: boolean) => {
            distance = next
            indicator.style.transition = animated ? `transform ${FADE_MS}ms ease-out, opacity ${FADE_MS}ms ease-out` : 'none'
            indicator.style.transform = `translate(-50%, ${next}px)`
            indicator.style.opacity = String(Math.min(1, next / (THRESHOLD / 2)))
        }

        const reset = () => {
            start = null
            pulling = false
            move(0, true)
            // 完全消失后再换回箭头，避免对勾在淡出时变样
            clearTimeout(idleTimer)
            idleTimer = setTimeout(() => setPhase('idle'), FADE_MS)
        }

        const handleStart = (event: TouchEvent) => {
            start = null
            if (refreshing || event.touches.length !== 1 || window.scrollY > 0 || !getPageRefresh()) return
            if (isInsideScrolledArea(event.target as Element, container)) return
            start = { x: event.touches[0].clientX, y: event.touches[0].clientY }
        }

        const handleMove = (event: TouchEvent) => {
            if (!start) return
            if (event.touches.length !== 1) {
                reset()
                return
            }
            const dx = event.touches[0].clientX - start.x
            const dy = event.touches[0].clientY - start.y

            if (!pulling) {
                if (dx === 0 && dy === 0) return
                // 向上滚动或左右滑动时交给浏览器处理
                if (dy <= Math.abs(dx) || !event.cancelable) {
                    start = null
                    return
                }
                pulling = true
                clearTimeout(idleTimer)
            }

            event.preventDefault()
            move(Math.max(0, Math.min(MAX_PULL, dy * 0.45)), false)
            setPhase(distance >= THRESHOLD ? 'ready' : 'pulling')
        }

        const handleEnd = async () => {
            if (!pulling) {
                start = null
                return
            }
            const refresh = getPageRefresh()
            if (distance < THRESHOLD || !refresh) {
                reset()
                return
            }

            start = null
            pulling = false
            refreshing = true
            move(THRESHOLD, true)
            setPhase('refreshing')
            const [succeeded] = await Promise.all([refresh().catch(() => false), wait(MIN_SPIN_MS)])
            // 成功后显示对勾再消失；失败时直接消失，原因由页面提示
            if (succeeded && !disposed) {
                setPhase('done')
                await wait(DONE_MS)
            }
            refreshing = false
            if (!disposed) reset()
        }

        const handleCancel = () => {
            if (!refreshing) reset()
        }

        container.addEventListener('touchstart', handleStart, { passive: true })
        container.addEventListener('touchmove', handleMove, { passive: false })
        container.addEventListener('touchend', handleEnd)
        container.addEventListener('touchcancel', handleCancel)
        return () => {
            disposed = true
            clearTimeout(idleTimer)
            root.style.overscrollBehaviorY = ''
            container.removeEventListener('touchstart', handleStart)
            container.removeEventListener('touchmove', handleMove)
            container.removeEventListener('touchend', handleEnd)
            container.removeEventListener('touchcancel', handleCancel)
        }
    }, [containerRef])

    return (
        <div
            ref={indicatorRef}
            data-slot="pull-to-refresh"
            data-phase={phase}
            data-keep-round
            className="pointer-events-none fixed left-1/2 top-[calc(env(safe-area-inset-top)-3rem)] z-40 flex size-10 items-center justify-center rounded-full border bg-background text-foreground opacity-0 shadow-md"
        >
            {phase === 'refreshing' && <Loader2 size={18} className="animate-spin" />}
            {phase === 'done' && <Check size={18} className="animate-in text-emerald-600 zoom-in-50 dark:text-emerald-400" />}
            {phase !== 'refreshing' && phase !== 'done' && (
                <ArrowDown size={18} className={cn('transition-transform duration-200', phase === 'ready' && 'rotate-180')} />
            )}
            <span role="status" className="sr-only">
                {phase === 'refreshing' ? '正在刷新' : phase === 'done' ? '已刷新' : ''}
            </span>
        </div>
    )
}
