import { useMemo, type ComponentProps, type ReactNode } from 'react'
import { AlertTriangle, LampCeiling, Lightbulb, Video, Zap } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import {
    Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger,
} from '@/components/ui/dialog'
import { cn } from '@/lib/utils'
import { getHmsSeverityMeta } from '../hms'
import { PrinterVideoDialog } from './PrinterVideoDialog'

const PRINT_STATUS_META: Record<string, { label: string, dot: string, pulse?: boolean }> = {
    RUNNING: { label: '打印中', dot: 'bg-emerald-500', pulse: true },
    PREPARE: { label: '准备中', dot: 'bg-sky-500', pulse: true },
    SLICING: { label: '切片中', dot: 'bg-sky-500', pulse: true },
    INIT: { label: '初始化', dot: 'bg-sky-500', pulse: true },
    PAUSE: { label: '暂停', dot: 'bg-amber-500' },
    FINISH: { label: '完成', dot: 'bg-emerald-500' },
    FAILED: { label: '失败', dot: 'bg-red-500' },
    IDLE: { label: '空闲', dot: 'bg-sky-500' },
    OFFLINE: { label: '离线', dot: 'bg-muted-foreground/50' },
}

const ACTIVE_STATUSES = new Set(['RUNNING', 'PREPARE', 'SLICING'])

const clampProgress = (value?: number) => Math.min(100, Math.max(0, value ?? 0))

const formatDeviceTemp = (t?: number) => {
    if (t === undefined || t === null || Number.isNaN(t)) return '--'
    return `${Number.isInteger(t) ? t : t.toFixed(1)}°C`
}

const formatDuration = (minutes?: number) => {
    if (!minutes || minutes <= 0) return '--'
    const h = Math.floor(minutes / 60)
    const m = minutes % 60
    return h > 0 ? `${h}小时${m}分钟` : `${m}分钟`
}

const formatFinishTime = (minutes?: number) => {
    if (!minutes || minutes <= 0) return '--'
    const d = new Date(Date.now() + minutes * 60000)
    return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

/** 图片右上角工具条中的圆形图标按钮 */
function ToolbarButton({ active, className, ...props }: ComponentProps<'button'> & { active?: boolean }) {
    return (
        <button
            type="button"
            {...props}
            className={cn(
                'relative inline-flex size-8 max-md:size-10 cursor-pointer items-center justify-center rounded-full transition-colors',
                'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                active
                    ? 'bg-amber-500/15 text-amber-600 hover:bg-amber-500/25 dark:text-amber-400'
                    : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                className,
            )}
        />
    )
}

function Section({ title, children }: { title: string, children: ReactNode }) {
    return (
        <section className="border-t border-border/60 px-5 py-4">
            <h3 className="mb-3 text-xs font-medium text-muted-foreground">{title}</h3>
            {children}
        </section>
    )
}

function Stat({ label, value, sub, highlight }: { label: ReactNode, value: ReactNode, sub?: ReactNode, highlight?: boolean }) {
    return (
        <div className="min-w-0">
            <p className={cn('truncate text-xs', highlight ? 'font-medium text-orange-600 dark:text-orange-400' : 'text-muted-foreground')}>{label}</p>
            <p className="mt-0.5 flex min-w-0 flex-wrap items-baseline gap-x-1 tabular-nums">
                <span className={cn('text-base font-semibold', highlight && 'text-orange-600 dark:text-orange-400')}>{value}</span>
                {sub && <span className="text-xs text-muted-foreground">{sub}</span>}
            </p>
        </div>
    )
}

type PrinterStatusCardProps = {
    loading: boolean
    info: API.DeviceCompleteVO | null
    printerName?: string
    deviceId?: string
    model?: string
    imageUrl: string
    /** 仅局域网模式可控制灯光、查看监控和 HMS */
    isIntranet: boolean
    showLightControls: boolean
    hasSecondLight: boolean
    power?: API.HomeAssistantEntityStateVO | null
    hmsErrors: API.HmsErrorVO[]
    videoOpen: boolean
    onVideoOpenChange: (open: boolean) => void
    onToggleLight: (type: 'chamberLight' | 'chamberLight2') => void
    onOpenHms: () => void
}

export function PrinterStatusCard({
    loading,
    info,
    printerName,
    deviceId,
    model,
    imageUrl,
    isIntranet,
    showLightControls,
    hasSecondLight,
    power,
    hmsErrors,
    videoOpen,
    onVideoOpenChange,
    onToggleLight,
    onOpenHms,
}: PrinterStatusCardProps) {
    const status = info?.status
    const printStatus = status?.printStatus
    const statusMeta = (printStatus && PRINT_STATUS_META[printStatus]) || { label: printStatus || '离线', dot: 'bg-muted-foreground/50' }
    const progress = clampProgress(status?.printProgress)
    const progressActive = !!printStatus && ACTIVE_STATUSES.has(printStatus)
    // 空闲、完成、离线时进度只是上一次任务的残留，弱化显示
    const progressMuted = !progressActive && printStatus !== 'PAUSE'
    const hmsMeta = getHmsSeverityMeta(hmsErrors[0]?.severity)
    const remainingTime = printStatus === 'RUNNING' ? status?.remainingTime : undefined

    const temperatures = useMemo(() => {
        const items: { key: string, label: string, current?: number, target?: number, active?: boolean }[] = [
            { key: 'bed', label: '热床', current: info?.bedTemp },
            { key: 'chamber', label: '仓温', current: info?.chamberTemp },
        ]
        if (info?.activeNozzle === 'left' || info?.activeNozzle === 'right') {
            items.push(
                { key: 'left', label: '左喷嘴', current: info.leftNozzleTemp, target: info.leftTargetNozzleTemp, active: info.activeNozzle === 'left' },
                { key: 'right', label: '右喷嘴', current: info.rightNozzleTemp, target: info.rightTargetNozzleTemp, active: info.activeNozzle === 'right' },
            )
        } else {
            items.push({ key: 'nozzle', label: '喷嘴', current: info?.nozzleTemp, target: info?.targetNozzleTemp })
        }
        return items
    }, [info])

    const fans = useMemo(() => [
        { key: 'cooling', label: '部件风扇', value: info?.fans?.coolingFanSpeedPercentage },
        { key: 'aux', label: '辅助风扇', value: info?.fans?.auxFanSpeedPercentage },
        { key: 'chamber', label: '外排风扇', value: info?.fans?.chamberFanSpeedPercentage },
        { key: 'secondaryAux', label: '第二辅助风扇', value: info?.fans?.secondaryAuxFanSpeedPercentage },
    ].filter((item): item is { key: string, label: string, value: number } => item.value != null && !Number.isNaN(item.value)), [info?.fans])

    if (loading) {
        return (
            <div className="space-y-4 rounded-xl border bg-card p-5 shadow-xs">
                <Skeleton className="aspect-[4/3] w-full rounded-lg" />
                <Skeleton className="h-8 w-1/3" />
                <Skeleton className="h-2 w-full" />
                <Skeleton className="h-12 w-full" />
            </div>
        )
    }

    return (
        <div className="flex flex-col overflow-hidden rounded-xl border bg-card text-card-foreground shadow-xs">
            {/* ── 打印机画面 ── */}
            <div className="relative flex aspect-[4/3] w-full shrink-0 items-center justify-center overflow-hidden bg-muted/40 p-4">
                <img
                    src={imageUrl}
                    alt={model || printerName || '打印机'}
                    className="pointer-events-none mt-4 max-h-[95%] max-w-[95%] scale-[1.1] object-contain drop-shadow-2xl transition-all duration-300"
                />

                {status?.taskImage && (
                    <Dialog>
                        <DialogTrigger asChild>
                            <button type="button" className="absolute inset-x-0 bottom-[16%] z-20 mx-auto w-[45%] max-w-[200px] cursor-pointer">
                                <img
                                    src={status.taskImage}
                                    alt="当前打印任务"
                                    className="w-full object-contain drop-shadow-md transition-transform duration-500 hover:scale-110"
                                />
                            </button>
                        </DialogTrigger>
                        <DialogContent mobileSheet={false} className="max-w-4xl border-none bg-transparent p-0 shadow-none">
                            <DialogHeader className="sr-only">
                                <DialogTitle>预览打印任务图</DialogTitle>
                                <DialogDescription>打印机当前任务的大尺寸预览</DialogDescription>
                            </DialogHeader>
                            <img src={status.taskImage} alt="当前打印任务大图" className="h-auto max-h-[85vh] w-full rounded-lg object-contain" />
                        </DialogContent>
                    </Dialog>
                )}

                {/* 打印状态 */}
                <span className="absolute left-3 top-3 z-30 inline-flex h-8 items-center gap-2 rounded-full border bg-background/85 px-3 text-xs font-medium shadow-xs backdrop-blur-md">
                    <span className="relative flex size-2">
                        {statusMeta.pulse && (
                            <span className={cn('absolute inline-flex size-full animate-ping rounded-full opacity-60 motion-reduce:animate-none', statusMeta.dot)} />
                        )}
                        <span className={cn('relative inline-flex size-2 rounded-full', statusMeta.dot)} />
                    </span>
                    {statusMeta.label}
                </span>

                {/* 控制工具条：右上角竖排 */}
                {isIntranet && (
                    <div className="absolute right-3 top-3 z-30 flex flex-col items-center gap-0.5 rounded-full border bg-background/85 p-0.5 shadow-xs backdrop-blur-md">
                        {showLightControls && (
                            <ToolbarButton
                                active={info?.chamberLight === 'on'}
                                onClick={() => onToggleLight('chamberLight')}
                                title={info?.chamberLight === 'on' ? '关闭主灯' : '打开主灯'}
                                aria-label="主灯"
                            >
                                <Lightbulb className="size-4" />
                            </ToolbarButton>
                        )}
                        {showLightControls && hasSecondLight && (
                            <ToolbarButton
                                active={info?.chamberLight2 === 'on'}
                                onClick={() => onToggleLight('chamberLight2')}
                                title={info?.chamberLight2 === 'on' ? '关闭副灯' : '打开副灯'}
                                aria-label="副灯"
                            >
                                <LampCeiling className="size-4" />
                            </ToolbarButton>
                        )}
                        {deviceId && (
                            <PrinterVideoDialog
                                open={videoOpen}
                                onOpenChange={onVideoOpenChange}
                                printerName={printerName}
                                deviceId={deviceId}
                                trigger={(
                                    <ToolbarButton title="实时监控" aria-label="实时监控">
                                        <Video className="size-4" />
                                    </ToolbarButton>
                                )}
                            />
                        )}
                        <ToolbarButton onClick={onOpenHms} title="HMS 异常" aria-label={`HMS 异常 ${hmsErrors.length} 条`}>
                            <AlertTriangle className={cn('size-4', hmsErrors.length > 0 && hmsMeta.iconClassName)} />
                            {hmsErrors.length > 0 && (
                                <span className="absolute -right-0.5 -top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-red-500 px-1 text-[10px] font-semibold leading-none text-white">
                                    {hmsErrors.length > 99 ? '99+' : hmsErrors.length}
                                </span>
                            )}
                        </ToolbarButton>
                    </div>
                )}

                {/* 实时功率 */}
                {isIntranet && power?.state && (
                    <span className="absolute bottom-3 left-3 z-30 inline-flex h-7 items-center gap-1 rounded-full border bg-background/85 px-2.5 text-xs shadow-xs backdrop-blur-md">
                        <Zap className="size-3.5 text-amber-500" />
                        <span className="font-semibold tabular-nums">{power.state}</span>
                        <span className="text-muted-foreground">{power.unit || 'W'}</span>
                    </span>
                )}
            </div>

            {/* ── 打印进度 ── */}
            <section className="space-y-3 px-5 py-4">
                <div>
                    <p className="text-xs font-medium text-muted-foreground">打印进度</p>
                    <p className={cn('mt-1.5 text-3xl font-semibold leading-none tracking-tight tabular-nums', progressMuted && 'text-muted-foreground')}>
                        {progress}<span className="ml-0.5 text-base font-medium text-muted-foreground">%</span>
                    </p>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                    <div
                        className={cn('relative h-full overflow-hidden rounded-full transition-all duration-500', progressMuted ? 'bg-foreground/25' : 'bg-primary')}
                        style={{ width: `${progress}%` }}
                    >
                        {progressActive && (
                            <div
                                className="printing-progress-stripes absolute inset-0"
                                style={{
                                    backgroundImage: 'linear-gradient(45deg, rgba(255,255,255,0.18) 25%, transparent 25%, transparent 50%, rgba(255,255,255,0.18) 50%, rgba(255,255,255,0.18) 75%, transparent 75%, transparent)',
                                    backgroundSize: '1rem 1rem',
                                }}
                            />
                        )}
                    </div>
                </div>
                <div className="grid grid-cols-3 gap-3 pt-1">
                    <Stat label="层数" value={info?.layerNum ?? '--'} sub={`/ ${info?.totalLayerNum ?? '--'}`} />
                    <Stat label="剩余时间" value={formatDuration(remainingTime)} />
                    <Stat label="预计完成" value={formatFinishTime(remainingTime)} />
                </div>
            </section>

            {/* ── 温度 ── */}
            <Section title="温度">
                <div className={cn('grid gap-x-3 gap-y-3', temperatures.length > 3 ? 'grid-cols-2 sm:grid-cols-4' : 'grid-cols-3')}>
                    {temperatures.map(item => (
                        <Stat
                            key={item.key}
                            label={item.active ? `${item.label} · 使用中` : item.label}
                            value={formatDeviceTemp(item.current)}
                            sub={item.target !== undefined ? `/ ${formatDeviceTemp(item.target)}` : undefined}
                            highlight={item.active}
                        />
                    ))}
                </div>
            </Section>

            {/* ── 风扇 ── */}
            {fans.length > 0 && (
                <Section title="风扇">
                    <div className="grid grid-cols-2 gap-x-4 gap-y-3 sm:gap-x-6">
                        {fans.map(item => {
                            const value = clampProgress(item.value)
                            return (
                                <div key={item.key} className="min-w-0 space-y-1.5">
                                    <div className="flex items-center justify-between gap-3 text-xs">
                                        <span className="truncate text-muted-foreground">{item.label}</span>
                                        <span className="shrink-0 font-semibold tabular-nums">{Math.round(item.value)}%</span>
                                    </div>
                                    <div className="h-1 overflow-hidden rounded-full bg-muted">
                                        <div className="h-full rounded-full bg-sky-500 transition-all duration-500" style={{ width: `${value}%` }} />
                                    </div>
                                </div>
                            )
                        })}
                    </div>
                </Section>
            )}
        </div>
    )
}
