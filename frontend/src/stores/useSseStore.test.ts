import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/user', () => ({ getCurrentUser: vi.fn() }))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn() } }))

class FakeEventSource {
    static readonly CONNECTING = 0
    static readonly OPEN = 1
    static readonly CLOSED = 2
    static instances: FakeEventSource[] = []

    readyState = FakeEventSource.CONNECTING
    onopen?: () => void
    onerror?: () => void
    private listeners: Array<(event: { data: string }) => void> = []

    constructor() {
        FakeEventSource.instances.push(this)
    }
    addEventListener(_type: string, listener: (event: { data: string }) => void) {
        this.listeners.push(listener)
    }
    close() {
        this.readyState = FakeEventSource.CLOSED
    }
    open() {
        this.readyState = FakeEventSource.OPEN
        this.onopen?.()
    }
    fail(readyState: number) {
        this.readyState = readyState
        this.onerror?.()
    }
    send(message: unknown) {
        this.listeners.forEach((listener) => listener({ data: JSON.stringify(message) }))
    }
}

const page = Object.assign(new EventTarget(), { visibilityState: 'visible' })
const setVisibility = (state: 'visible' | 'hidden') => {
    page.visibilityState = state
    page.dispatchEvent(new Event('visibilitychange'))
}
const latest = () => FakeEventSource.instances.at(-1)!

describe('useSseStore', () => {
    let store: typeof import('@/stores/useSseStore').useSseStore
    let users: typeof import('@/stores/useLoginUserStore').useLoginUserStore

    beforeAll(async () => {
        vi.stubGlobal('document', page)
        vi.stubGlobal('window', { location: { protocol: 'http:', host: 'localhost' } })
        vi.stubGlobal('EventSource', FakeEventSource)
        store = (await import('@/stores/useSseStore')).useSseStore
        users = (await import('@/stores/useLoginUserStore')).useLoginUserStore
    })

    beforeEach(() => {
        vi.useFakeTimers()
        store.getState().onDataUpdateMap.clear()
        users.getState().resetLoginUser()
        FakeEventSource.instances = []
        page.visibilityState = 'visible'
        users.getState().setLoginUser({ id: 1, username: 'tester', isIntranet: true })
    })
    afterEach(() => vi.useRealTimers())

    it('shares one connection and forwards device updates', () => {
        const home = vi.fn()
        const device = vi.fn()
        store.getState().subscribe('home', home)
        store.getState().subscribe('device', device)
        expect(FakeEventSource.instances).toHaveLength(1)

        latest().open()
        expect(home).not.toHaveBeenCalled()

        latest().send({ type: 'notification', action: 'device_update', data: { deviceId: 'P1' } })
        expect(home).toHaveBeenCalledWith('P1')
        expect(device).toHaveBeenCalledWith('P1')
    })

    it('disconnects in the background, then reconnects and refreshes', () => {
        const callback = vi.fn()
        store.getState().subscribe('home', callback)
        const first = latest()
        first.open()

        setVisibility('hidden')
        expect(first.readyState).toBe(FakeEventSource.CLOSED)

        setVisibility('visible')
        expect(FakeEventSource.instances).toHaveLength(2)
        expect(callback).toHaveBeenCalledTimes(1)
        expect(callback).toHaveBeenCalledWith()
    })

    it('refreshes after the browser reconnects', () => {
        const callback = vi.fn()
        store.getState().subscribe('home', callback)
        latest().open()
        latest().fail(FakeEventSource.CONNECTING)
        expect(callback).not.toHaveBeenCalled()
        latest().open()
        expect(callback).toHaveBeenCalledTimes(1)
    })

    it('retries with a growing delay when the server refuses the connection', () => {
        store.getState().subscribe('home', vi.fn())
        latest().fail(FakeEventSource.CLOSED)
        vi.advanceTimersByTime(5000)
        expect(FakeEventSource.instances).toHaveLength(2)

        latest().fail(FakeEventSource.CLOSED)
        vi.advanceTimersByTime(9999)
        expect(FakeEventSource.instances).toHaveLength(2)
        vi.advanceTimersByTime(1)
        expect(FakeEventSource.instances).toHaveLength(3)
    })

    it('only refreshes on return when push is not available', () => {
        users.getState().setLoginUser({ id: 1, username: 'tester', isIntranet: false })
        const callback = vi.fn()
        store.getState().subscribe('home', callback)
        setVisibility('hidden')
        setVisibility('visible')
        expect(FakeEventSource.instances).toHaveLength(0)
        expect(callback).toHaveBeenCalledTimes(1)
    })

    it('disconnects on logout', () => {
        store.getState().subscribe('home', vi.fn())
        users.getState().resetLoginUser()
        expect(latest().readyState).toBe(FakeEventSource.CLOSED)
        vi.advanceTimersByTime(120000)
        expect(FakeEventSource.instances).toHaveLength(1)
    })
})
