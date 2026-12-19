import type { KeyboardEvent } from 'react'
import { AlertTriangle, CheckCircle2, ChevronRight, Clock, PowerOff, Sparkles } from 'lucide-react'
import { cn } from '@/lib/utils'
import {
    formatDuration,
    formatEta,
    getPrinterImage,
    getPrinterStatusMeta,
    getStatusHint,
    type PrinterStatusMeta,
} from './homeUtils'

interface PrinterCardProps {
    printer: API.PrinterHomeSummaryVO
    onOpen: (printer: API.PrinterHomeSummaryVO) => void
}

function handleKey(e: KeyboardEvent, open: () => void) {
    if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault()
        open()
    }
}

function StatusBadge({ meta }: { meta: PrinterStatusMeta }) {
    const pulsing = meta.group === 'active'
    return (
        <span
            className="inline-flex shrink-0 items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-medium"
            data-keep-round
            style={{
                color: meta.color,
                backgroundColor: `${meta.color}1a`,
                boxShadow: `inset 0 0 0 1px ${meta.color}33`,
            }}
        >
            <span className="relative flex h-1.5 w-1.5" data-keep-round>
                {pulsing && (
                    <span
                        className="absolute inline-flex h-full w-full animate-ping rounded-full opacity-75"
                        style={{ backgroundColor: meta.color }}
                    />
                )}
                <span className="relative inline-flex h-1.5 w-1.5 rounded-full" style={{ backgroundColor: meta.color }} />
            </span>
            {meta.label}
        </span>
    )
}

function ProgressBar({ percent, color, animated, className }: { percent: number; color: string; animated: boolean; className?: string }) {
    return (
        <div className={cn('relative h-1.5 w-full overflow-hidden rounded-full bg-foreground/[0.08]', className)} data-keep-round>
            <div
                className="relative h-full overflow-hidden rounded-full transition-[width] duration-700"
                style={{ width: `${percent}%`, backgroundColor: color }}
            >
                {animated && (
                    <div
                        className="printing-progress-stripes absolute inset-0"
                        style={{
                            backgroundImage: 'linear-gradient(45deg, rgba(255,255,255,0.22) 25%, transparent 25%, transparent 50%, rgba(255,255,255,0.22) 50%, rgba(255,255,255,0.22) 75%, transparent 75%, transparent)',
                            backgroundSize: '1rem 1rem',
                        }}
                    />
                )}
            </div>
        </div>
    )
}

function HintIcon({ meta, size = 14 }: { meta: PrinterStatusMeta; size?: number }) {
    if (meta.key === 'FAILED') return <AlertTriangle size={size} />
    if (meta.key === 'FINISH') return <CheckCircle2 size={size} />
    if (meta.group === 'offline') return <PowerOff size={size} />
    if (meta.group === 'active') return <Sparkles size={size} />
    return <Clock size={size} />
}

function getPrinterView(printer: API.PrinterHomeSummaryVO) {
    const meta = getPrinterStatusMeta(printer.status)
    const percent = Math.min(Math.max(printer.mcPercent ?? 0, 0), 100)
    return {
        meta,
        percent,
        showProgress: meta.showProgress,
        remaining: formatDuration(printer.remainingTime),
        eta: meta.key === 'RUNNING' ? formatEta(printer.remainingTime) : null,
        image: getPrinterImage(printer.model),
        offline: meta.group === 'offline',
    }
}

/** 桌面端打印机卡片：顶部状态色条 + 带状态光晕的机身展台 + 进度/提示脚注 */
export function PrinterCard({ printer, onOpen }: PrinterCardProps) {
    const { meta, percent, showProgress, remaining, eta, image, offline } = getPrinterView(printer)
    const open = () => onOpen(printer)

    return (
        <div
            role="button"
            tabIndex={0}
            onClick={open}
            onKeyDown={(e) => handleKey(e, open)}
            aria-label={`${printer.name || '未命名打印机'}，${meta.label}`}
            className={cn(
                'group relative flex cursor-pointer flex-col overflow-hidden rounded-xl border bg-card text-card-foreground shadow-xs',
                'transition-[transform,box-shadow,border-color] duration-200 hover:-translate-y-0.5 hover:border-foreground/15 hover:shadow-md',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
            )}
        >
            {/* 状态色条 */}
            <div
                className="absolute inset-x-0 top-0 h-[3px]"
                style={{ backgroundColor: meta.color, opacity: offline ? 0.35 : 1 }}
            />

            <div className="flex items-start justify-between gap-3 px-4 pt-4">
                <div className="min-w-0">
                    <div className="truncate text-sm font-semibold tracking-tight text-foreground" title={printer.name}>
                        {printer.name || '未命名打印机'}
                    </div>
                    <div className="mt-0.5 font-mono text-[11px] uppercase tracking-wide text-muted-foreground">
                        {printer.model || '未知机型'}
                    </div>
                </div>
                <StatusBadge meta={meta} />
            </div>

            {/* 机身展台 */}
            <div className="relative mx-4 mt-3 flex h-40 items-center justify-center">
                <div
                    className="pointer-events-none absolute inset-0 rounded-lg transition-opacity duration-300"
                    style={{
                        background: `radial-gradient(ellipse 60% 55% at 50% 62%, ${meta.color}${offline ? '14' : '29'} 0%, transparent 72%)`,
                    }}
                />
                {/* 展台地面 */}
                <div className="pointer-events-none absolute inset-x-8 bottom-1 h-3 rounded-[50%] bg-foreground/[0.06] blur-[3px]" />
                <img
                    src={image}
                    alt={printer.model || '打印机图片'}
                    loading="lazy"
                    className={cn(
                        'relative max-h-full max-w-full object-contain transition-transform duration-500 group-hover:scale-[1.04]',
                        offline && 'opacity-55 grayscale',
                    )}
                />
            </div>

            <div className="mt-3 border-t px-4 py-3">
                {showProgress ? (
                    <>
                        <div className="flex items-end justify-between gap-3">
                            <span className="text-2xl font-semibold leading-none tabular-nums tracking-tight text-foreground">
                                {percent}
                                <span className="ml-0.5 text-sm font-medium text-muted-foreground">%</span>
                            </span>
                            <div className="min-w-0 text-right text-[11px] leading-tight tabular-nums">
                                {eta ? (
                                    <>
                                        <div className="text-muted-foreground">剩余 {remaining}</div>
                                        <div className="mt-0.5 font-medium text-foreground">预计 {eta} 完成</div>
                                    </>
                                ) : (
                                    <div className="text-muted-foreground">{remaining ? `剩余 ${remaining}` : meta.label}</div>
                                )}
                            </div>
                        </div>
                        <ProgressBar
                            className="mt-2.5"
                            percent={percent}
                            color={meta.color}
                            animated={meta.key === 'RUNNING'}
                        />
                    </>
                ) : (
                    <div className="flex h-[38px] items-center justify-between gap-2 text-xs text-muted-foreground">
                        <span className="inline-flex min-w-0 items-center gap-1.5">
                            <span style={{ color: offline ? undefined : meta.color }}>
                                <HintIcon meta={meta} />
                            </span>
                            <span className="truncate">{getStatusHint(meta)}</span>
                        </span>
                        <ChevronRight
                            size={15}
                            className="shrink-0 opacity-0 transition-all duration-200 group-hover:translate-x-0.5 group-hover:opacity-100"
                        />
                    </div>
                )}
            </div>
        </div>
    )
}

/** 移动端打印机行：缩略图 + 名称 + 状态，工作中时整行底部铺进度 */
export function PrinterRow({ printer, onOpen }: PrinterCardProps) {
    const { meta, percent, showProgress, remaining, eta, image, offline } = getPrinterView(printer)
    const open = () => onOpen(printer)

    return (
        <div
            role="button"
            tabIndex={0}
            onClick={open}
            onKeyDown={(e) => handleKey(e, open)}
            aria-label={`${printer.name || '未命名打印机'}，${meta.label}`}
            className="relative flex cursor-pointer flex-col gap-2.5 overflow-hidden rounded-xl border bg-card p-3 text-card-foreground shadow-xs transition-colors active:bg-muted/60"
        >
            <div
                className="absolute inset-y-0 left-0 w-[3px]"
                style={{ backgroundColor: meta.color, opacity: offline ? 0.35 : 1 }}
            />
            <div className="flex items-center gap-3">
                <div
                    className="relative flex h-14 w-14 shrink-0 items-center justify-center rounded-lg p-1"
                    style={{ background: `radial-gradient(circle at 50% 60%, ${meta.color}${offline ? '12' : '26'} 0%, transparent 70%)` }}
                >
                    <img
                        src={image}
                        alt={printer.model || '打印机图片'}
                        loading="lazy"
                        className={cn('max-h-full max-w-full object-contain', offline && 'opacity-55 grayscale')}
                    />
                </div>
                <div className="min-w-0 flex-1">
                    <div className="flex items-center justify-between gap-2">
                        <span className="truncate text-sm font-semibold text-foreground">{printer.name || '未命名打印机'}</span>
                        <StatusBadge meta={meta} />
                    </div>
                    <div className="mt-1 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                        <span className="font-mono uppercase tracking-wide">{printer.model || '未知机型'}</span>
                        {showProgress ? (
                            <span className="tabular-nums">
                                <span className="font-semibold text-foreground">{percent}%</span>
                                {eta ? ` · ${eta} 完成` : remaining ? ` · 剩 ${remaining}` : ''}
                            </span>
                        ) : (
                            <span className="truncate">{getStatusHint(meta)}</span>
                        )}
                    </div>
                </div>
            </div>
            {showProgress && (
                <ProgressBar percent={percent} color={meta.color} animated={meta.key === 'RUNNING'} />
            )}
        </div>
    )
}
