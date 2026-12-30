import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRefresher } from '@/utils/refresher'

describe('createRefresher', () => {
    beforeEach(() => vi.useFakeTimers())
    afterEach(() => vi.useRealTimers())

    it('runs at once, then merges requests within the interval into one', async () => {
        const task = vi.fn().mockResolvedValue(undefined)
        const refresher = createRefresher(task, 3000)

        refresher.request()
        expect(task).toHaveBeenCalledTimes(1)

        refresher.request()
        refresher.request()
        await vi.advanceTimersByTimeAsync(2999)
        expect(task).toHaveBeenCalledTimes(1)
        await vi.advanceTimersByTimeAsync(1)
        expect(task).toHaveBeenCalledTimes(2)

        await vi.advanceTimersByTimeAsync(10000)
        expect(task).toHaveBeenCalledTimes(2)
    })

    it('runs again after a slow task when a request arrived meanwhile', async () => {
        let finish = () => {}
        const task = vi.fn(() => new Promise<void>((resolve) => { finish = resolve }))
        const refresher = createRefresher(task, 0)

        refresher.request()
        refresher.request()
        await vi.advanceTimersByTimeAsync(5000)
        expect(task).toHaveBeenCalledTimes(1)

        finish()
        await vi.advanceTimersByTimeAsync(0)
        expect(task).toHaveBeenCalledTimes(2)
    })

    it('keeps working after a failure and stops when asked', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {})
        const task = vi.fn().mockRejectedValue(new Error('offline'))
        const refresher = createRefresher(task, 1000)

        refresher.request()
        await vi.advanceTimersByTimeAsync(1000)
        refresher.request()
        expect(task).toHaveBeenCalledTimes(2)

        refresher.request()
        refresher.stop()
        await vi.advanceTimersByTimeAsync(5000)
        refresher.request()
        expect(task).toHaveBeenCalledTimes(2)
    })
})
