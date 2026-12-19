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

/** 名称与型号相同（如名称就叫 H2D）时不再重复显示型号 */
function getModelLabel(printer: API.PrinterHomeSummaryVO) {
    const model = printer.model?.trim()
    if (!model) return printer.name ? '未知机型' : null
    const norm = (v?: string) => (v || '').toUpperCase().replace(/[\s_-]/g, '')
    return norm(model) === norm(printer.name) ? null : model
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
        modelLabel: getModelLabel(printer),
    }
}

/** 桌面端打印机卡片：顶部状态色条 + 带状态光晕的机身展台 + 进度/提示脚注 */
export function PrinterCard({ printer, onOpen }: PrinterCardProps) {
    const { meta, percent, showProgress, remaining, eta, image, offline, modelLabel } = getPrinterView(printer)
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
                    {modelLabel && (
                        <div className="mt-0.5 font-mono text-[11px] uppercase tracking-wide text-muted-foreground">
                            {modelLabel}
                        </div>
                    )}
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
    const { meta, percent, showProgress, remaining, eta, image, offline, modelLabel } = getPrinterView(printer)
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
                        <span className="font-mono uppercase tracking-wide">{modelLabel}</span>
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

/**
 * 桌面端单台打印机时的整宽横向大卡：左侧大机身展台，右侧状态、大号进度与预计完成时间。
 * 只有一台设备时没有「挑哪台看」的需要，把整行都给这台设备。
 */
export function PrinterHeroCard({ printer, onOpen }: PrinterCardProps) {
    const { meta, percent, showProgress, remaining, eta, image, offline, modelLabel } = getPrinterView(printer)
    const open = () => onOpen(printer)

    return (
        <div
            role="button"
            tabIndex={0}
            onClick={open}
            onKeyDown={(e) => handleKey(e, open)}
            aria-label={`${printer.name || '未命名打印机'}，${meta.label}`}
            className={cn(
                'group relative grid cursor-pointer grid-cols-[minmax(200px,38%)_minmax(0,1fr)] overflow-hidden rounded-xl border bg-card text-card-foreground shadow-xs',
                'transition-[box-shadow,border-color] duration-200 hover:border-foreground/15 hover:shadow-md',
                'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
            )}
        >
            {/* 左侧状态色条 */}
            <div
                className="absolute inset-y-0 left-0 z-10 w-[3px]"
                style={{ backgroundColor: meta.color, opacity: offline ? 0.35 : 1 }}
            />

            {/* 机身展台 */}
            <div className="relative flex min-h-[260px] items-center justify-center border-r bg-muted/30 p-6">
                <div
                    className="pointer-events-none absolute inset-0"
                    style={{
                        background: `radial-gradient(ellipse 65% 55% at 50% 60%, ${meta.color}${offline ? '14' : '2e'} 0%, transparent 72%)`,
                    }}
                />
                <div className="pointer-events-none absolute inset-x-[18%] bottom-7 h-4 rounded-[50%] bg-foreground/[0.07] blur-[4px]" />
                <img
                    src={image}
                    alt={printer.model || '打印机图片'}
                    className={cn(
                        'relative max-h-[220px] max-w-full object-contain transition-transform duration-500 group-hover:scale-[1.03]',
                        offline && 'opacity-55 grayscale',
                    )}
                />
            </div>

            {/* 信息区 */}
            <div className="flex min-w-0 flex-col p-6">
                <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0">
                        <div className="truncate text-xl font-semibold tracking-tight text-foreground" title={printer.name}>
                            {printer.name || '未命名打印机'}
                        </div>
                        {modelLabel && (
                            <div className="mt-1 font-mono text-xs uppercase tracking-wide text-muted-foreground">
                                {modelLabel}
                            </div>
                        )}
                    </div>
                    <StatusBadge meta={meta} />
                </div>

                {showProgress ? (
                    <div className="mt-auto pt-6">
                        <div className="flex items-center justify-between gap-6 text-xs font-medium text-muted-foreground">
                            <span>打印进度</span>
                            {eta && <span>预计完成</span>}
                        </div>
                        <div className="mt-2 flex items-baseline justify-between gap-6 leading-none">
                            <span>
                                <span className="text-5xl font-semibold tabular-nums tracking-tight text-foreground">{percent}</span>
                                <span className="ml-1 text-lg font-medium text-muted-foreground">%</span>
                            </span>
                            {eta && (
                                <span className="text-2xl font-semibold tabular-nums tracking-tight text-foreground">{eta}</span>
                            )}
                        </div>
                        <ProgressBar
                            className="mt-4 h-2.5"
                            percent={percent}
                            color={meta.color}
                            animated={meta.key === 'RUNNING'}
                        />
                        <div className="mt-3 flex items-center justify-between gap-3 text-sm text-muted-foreground tabular-nums">
                            <span>
                                {remaining ? <>剩余 <span className="font-medium text-foreground">{remaining}</span></> : meta.label}
                            </span>
                            <span className="inline-flex shrink-0 items-center gap-0.5 text-xs opacity-0 transition-opacity duration-200 group-hover:opacity-100">
                                查看设备
                                <ChevronRight size={14} />
                            </span>
                        </div>
                    </div>
                ) : (
                    <div className="mt-auto flex items-center justify-between gap-3 pt-6">
                        <span className="inline-flex min-w-0 items-center gap-2.5 text-base text-foreground">
                            <span
                                className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full"
                                data-keep-round
                                style={{
                                    color: offline ? undefined : meta.color,
                                    backgroundColor: offline ? undefined : `${meta.color}1a`,
                                }}
                            >
                                <HintIcon meta={meta} size={17} />
                            </span>
                            <span className="truncate">{getStatusHint(meta)}</span>
                        </span>
                        <span className="inline-flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground transition-colors group-hover:text-foreground">
                            查看设备
                            <ChevronRight size={14} />
                        </span>
                    </div>
                )}
            </div>
        </div>
    )
}
