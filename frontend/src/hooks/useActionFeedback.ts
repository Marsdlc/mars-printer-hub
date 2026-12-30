import { useCallback, useEffect, useRef, useState } from 'react'

// 局域网内请求几十毫秒就返回，至少显示这么久才看得出执行过
const MIN_BUSY_MS = 600
const DONE_MS = 1200

export type FeedbackPhase = 'idle' | 'busy' | 'done'

/**
 * 让很快就完成的操作也有可见的反馈：先进入 busy，成功后短暂进入 done。
 * 连续触发时以最后一次为准。
 */
export function useActionFeedback<Action extends string>() {
    const [state, setState] = useState<{ action: Action; phase: 'busy' | 'done' } | null>(null)
    const runIdRef = useRef(0)

    // 卸载后不再更新状态
    useEffect(() => () => {
        runIdRef.current += 1
    }, [])

    useEffect(() => {
        if (state?.phase !== 'done') return
        const timer = setTimeout(() => setState(null), DONE_MS)
        return () => clearTimeout(timer)
    }, [state])

    /** task 返回是否成功，失败原因由它自行提示 */
    const run = useCallback(async (action: Action, task: () => Promise<boolean>) => {
        const runId = ++runIdRef.current
        setState({ action, phase: 'busy' })
        const [succeeded] = await Promise.all([
            task().catch(() => false),
            new Promise((resolve) => setTimeout(resolve, MIN_BUSY_MS)),
        ])
        if (runId === runIdRef.current) setState(succeeded ? { action, phase: 'done' } : null)
        return succeeded
    }, [])

    const phaseOf = (action: Action): FeedbackPhase => (state?.action === action ? state.phase : 'idle')

    return { run, phaseOf, busy: state?.phase === 'busy' }
}
