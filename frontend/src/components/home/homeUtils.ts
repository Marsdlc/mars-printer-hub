import { statusMap } from '@/assets/config/statusMap'

import a1Img from '@/assets/images/printer/home/a1.webp'
import a1MiniImg from '@/assets/images/printer/home/a1_mini.webp'
import a2lImg from '@/assets/images/printer/home/a2l.webp'
import x1cImg from '@/assets/images/printer/home/x1c.webp'
import x2dImg from '@/assets/images/printer/home/x2d.webp'
import p1sImg from '@/assets/images/printer/home/p1s.webp'
import p2sImg from '@/assets/images/printer/home/p2s.webp'
import p3cImg from '@/assets/images/printer/home/p3c.webp'
import h2dImg from '@/assets/images/printer/home/h2d.webp'
import h2sImg from '@/assets/images/printer/home/h2s.webp'
import h2cImg from '@/assets/images/printer/home/h2c.webp'
import h3cImg from '@/assets/images/printer/home/h3c.webp'

const printerImages: Record<string, string> = {
    A1: a1Img,
    A1MINI: a1MiniImg,
    A2L: a2lImg,
    X1C: x1cImg,
    X1E: x1cImg,
    X2D: x2dImg,
    P1S: p1sImg,
    P1P: p1sImg,
    P2S: p2sImg,
    P3C: p3cImg,
    H2D: h2dImg,
    H2S: h2sImg,
    H2C: h2cImg,
    H3C: h3cImg,
}

/** 机型文本可能带空格或连字符（如 "A1 mini"），统一归一化后再匹配图片 */
export function getPrinterImage(model?: string) {
    const key = (model || '').toUpperCase().replace(/[\s_-]/g, '')
    return printerImages[key] || p1sImg
}

/**
 * 打印机状态分组：主页只关心「在干活 / 待命 / 需要处理 / 不在线」四类，
 * 细分状态保留原始文案，分组决定颜色与排布。
 */
export type StatusGroup = 'active' | 'ready' | 'attention' | 'offline'

export interface PrinterStatusMeta {
    key: string
    label: string
    group: StatusGroup
    /** 状态主色，亮暗主题通用 */
    color: string
    /** 是否展示进度信息 */
    showProgress: boolean
}

const statusGroupMap: Record<string, { group: StatusGroup; color: string; showProgress?: boolean }> = {
    RUNNING: { group: 'active', color: '#10b981', showProgress: true },
    PREPARE: { group: 'active', color: '#6366f1', showProgress: true },
    SLICING: { group: 'active', color: '#a855f7' },
    PAUSE: { group: 'attention', color: '#f59e0b', showProgress: true },
    FAILED: { group: 'attention', color: '#ef4444' },
    IDLE: { group: 'ready', color: '#3b82f6' },
    INIT: { group: 'ready', color: '#3b82f6' },
    FINISH: { group: 'ready', color: '#14b8a6' },
    OFFLINE: { group: 'offline', color: '#9ca3af' },
}

export const statusGroupMeta: Record<StatusGroup, { label: string; color: string }> = {
    active: { label: '工作中', color: '#10b981' },
    attention: { label: '需处理', color: '#f59e0b' },
    ready: { label: '空闲', color: '#3b82f6' },
    offline: { label: '离线', color: '#9ca3af' },
}

export const statusGroupOrder: StatusGroup[] = ['active', 'attention', 'ready', 'offline']

export function getPrinterStatusMeta(status?: string): PrinterStatusMeta {
    const key = status?.toUpperCase?.() || ''
    const meta = statusGroupMap[key]
    return {
        key,
        label: statusMap[key] || status || '未知状态',
        group: meta?.group ?? 'offline',
        color: meta?.color ?? '#9ca3af',
        showProgress: !!meta?.showProgress,
    }
}

/** 不同状态下卡片底部的一句话说明 */
export function getStatusHint(meta: PrinterStatusMeta) {
    switch (meta.key) {
        case 'IDLE':
        case 'INIT':
            return '待命中，可开始新任务'
        case 'FINISH':
            return '任务已完成，记得取件'
        case 'FAILED':
            return '任务失败，请检查设备'
        case 'SLICING':
            return '正在切片…'
        case 'OFFLINE':
            return '设备未连接'
        default:
            return meta.label
    }
}

export function formatDuration(minutes?: number) {
    if (!minutes || minutes <= 0) return null
    const hours = Math.floor(minutes / 60)
    const mins = Math.round(minutes % 60)
    if (hours > 0) return mins > 0 ? `${hours}小时${mins}分` : `${hours}小时`
    return `${mins}分钟`
}

/** 根据剩余分钟数推算预计完成的钟点，跨天时带上「明天」等前缀 */
export function formatEta(minutes?: number, now = new Date()) {
    if (!minutes || minutes <= 0) return null
    const eta = new Date(now.getTime() + minutes * 60_000)
    const hhmm = `${String(eta.getHours()).padStart(2, '0')}:${String(eta.getMinutes()).padStart(2, '0')}`
    const dayDiff = Math.round(
        (new Date(eta.getFullYear(), eta.getMonth(), eta.getDate()).getTime()
            - new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()) / 86_400_000,
    )
    if (dayDiff === 0) return hhmm
    if (dayDiff === 1) return `明天 ${hhmm}`
    return `${eta.getMonth() + 1}月${eta.getDate()}日 ${hhmm}`
}

/** 列表用的短时间：刚刚 / N 分钟前 / 今天 HH:mm / 昨天 HH:mm / MM-DD */
export function formatRelativeTime(time?: string | number | Date | null, now = new Date()) {
    if (!time) return '-'
    const date = new Date(time)
    if (Number.isNaN(date.getTime())) return '-'
    const diffMin = Math.floor((now.getTime() - date.getTime()) / 60_000)
    const hhmm = `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
    if (diffMin >= 0 && diffMin < 1) return '刚刚'
    if (diffMin >= 0 && diffMin < 60) return `${diffMin} 分钟前`
    const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
    const dayDiff = Math.round((startOfDay(now) - startOfDay(date)) / 86_400_000)
    if (dayDiff === 0) return `今天 ${hhmm}`
    if (dayDiff === 1) return `昨天 ${hhmm}`
    const md = `${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
    if (date.getFullYear() === now.getFullYear()) return md
    return `${date.getFullYear()}-${md}`
}

/** 耗材颜色统一成 #RRGGBB（后端可能返回 RRGGBBAA 或无 # 前缀） */
export function normalizeColor(color?: string) {
    if (!color) return undefined
    if (/^[0-9A-Fa-f]{8}$/.test(color)) return `#${color.substring(0, 6)}`
    if (/^[0-9A-Fa-f]{6}$/.test(color)) return `#${color}`
    if (/^#[0-9A-Fa-f]{8}$/.test(color)) return color.substring(0, 7)
    return color
}

export function getLuminance(hex?: string) {
    if (!hex || !/^#[0-9A-Fa-f]{6}$/.test(hex)) return undefined
    const rgb = parseInt(hex.slice(1), 16)
    return (((rgb >> 16) & 255) * 299 + ((rgb >> 8) & 255) * 587 + (rgb & 255) * 114) / 1000
}

/** 剩余百分比对应的警示色：≤5% 红，其余琥珀 */
export function getStockColor(percent: number) {
    if (percent <= 5) return '#ef4444'
    if (percent <= 30) return '#f59e0b'
    return '#10b981'
}

/**
 * 耗材使用记录状态（SpoolUsedRecord.status），与后端 TaskStatusEnum 一一对应。
 * 注意后端没有单独的「失败」：打印未达到 100% 就结束时（失败、中止）都记为 CANCEL。
 */
export const TaskStatus = {
    SUCCESS: 2,
    CANCEL: 3,
    PRINTING: 4,
} as const

/** 使用记录状态文字的颜色：成功走中性色不抢眼，未完成用琥珀色提醒，进行中用蓝色 */
export function getTaskStatusTone(status?: number) {
    switch (status) {
        case TaskStatus.SUCCESS:
            return 'text-muted-foreground'
        case TaskStatus.CANCEL:
            return 'text-amber-600 dark:text-amber-400'
        case TaskStatus.PRINTING:
            return 'text-sky-600 dark:text-sky-400'
        default:
            return 'text-muted-foreground'
    }
}
