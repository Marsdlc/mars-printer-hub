import { useCallback } from 'react'
import { useNavigate } from 'react-router-dom'

/**
 * 返回上一页，这样列表能恢复筛选条件和滚动位置。
 * 直接打开链接、没有上一页时进入 fallback。
 */
export function useGoBack(fallback: string) {
    const navigate = useNavigate()

    return useCallback(() => {
        // idx 是 React Router 记录的站内历史序号，0 表示进入站点后的第一个页面
        const index = (window.history.state as { idx?: number } | null)?.idx ?? 0
        if (index > 0) {
            navigate(-1)
        } else {
            navigate(fallback, { replace: true })
        }
    }, [fallback, navigate])
}
