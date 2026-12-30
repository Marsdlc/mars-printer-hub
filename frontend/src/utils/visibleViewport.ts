/**
 * 手机键盘弹出时不会缩小页面，固定在底部的内容会被挡住。
 * 把键盘高度和可见高度写入 CSS 变量，供底部弹窗避让。
 */
export function trackVisibleViewport() {
    const viewport = window.visualViewport
    if (!viewport) return () => undefined

    const root = document.documentElement

    const clear = () => {
        root.style.removeProperty('--keyboard-inset')
        root.style.removeProperty('--visible-height')
    }

    const update = () => {
        const covered = Math.round(window.innerHeight - viewport.height)
        // 双指缩放也会改变可见区域，不是键盘
        if (viewport.scale > 1.01 || covered <= 0) {
            clear()
            return
        }

        // iOS 会把页面向上推，推上去的部分不需要再避让
        const inset = `${Math.max(0, Math.round(covered - viewport.offsetTop))}px`
        const height = `${Math.round(viewport.height)}px`
        if (root.style.getPropertyValue('--keyboard-inset') === inset
            && root.style.getPropertyValue('--visible-height') === height) return
        root.style.setProperty('--keyboard-inset', inset)
        root.style.setProperty('--visible-height', height)

        // 弹窗变矮后，正在输入的内容可能被滚出可见范围
        const active = document.activeElement
        if (active?.closest('[data-slot="dialog-content"]')) {
            active.scrollIntoView({ block: 'nearest' })
        }
    }

    viewport.addEventListener('resize', update)
    viewport.addEventListener('scroll', update)
    return () => {
        viewport.removeEventListener('resize', update)
        viewport.removeEventListener('scroll', update)
        clear()
    }
}
