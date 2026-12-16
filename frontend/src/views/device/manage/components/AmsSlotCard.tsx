import { useId, type CSSProperties } from 'react'
import { Link2Off, Loader2 } from 'lucide-react'
import { cn } from '@/lib/utils'
import { formatColor, getSlotDisplayName, trayPresenceLabel } from '../deviceManage.utils'

/** 剩余百分比低于该值时以警示色提示 */
const LOW_REMAINING_PERCENT = 15

const RING_RADIUS = 44
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS

const getLuminance = (hex?: string) => {
    if (!hex || !/^#[0-9A-Fa-f]{6}$/.test(hex)) return undefined
    const rgb = parseInt(hex.slice(1), 16)
    return (((rgb >> 16) & 255) * 299 + ((rgb >> 8) & 255) * 587 + (rgb & 255) * 114) / 1000
}

type SlotState = 'bound' | 'unbound' | 'reading' | 'empty'

const getSlotState = (slot: API.AmsSlotsVO): SlotState => {
    if (slot.spoolId) return 'bound'
    if (slot.presence === 'READING') return 'reading'
    if (slot.trayColor || slot.trayType || slot.presence === 'LOADED') return 'unbound'
    return 'empty'
}

type SpoolGraphicProps = {
    state: SlotState
    color?: string
    /** 0-100，仅已绑定耗材时显示进度环 */
    percent?: number
}

/** 侧视料盘：外圈为剩余量进度环，内盘为耗材颜色及缠绕纹理 */
function SpoolGraphic({ state, color, percent }: SpoolGraphicProps) {
    const maskId = useId()
    const hasFilament = (state === 'bound' || state === 'unbound') && !!color
    const luminance = getLuminance(color)
    const light = luminance != null && luminance > 200
    // 极浅/极深的耗材色在某一主题下会与背景融为一体，给进度环加一圈描边
    const extreme = luminance != null && (luminance > 200 || luminance < 50)
    const progress = state === 'bound' && percent != null ? Math.min(100, Math.max(0, percent)) : null

    return (
        <svg viewBox="0 0 100 100" className="block h-full w-full" aria-hidden="true">
            <defs>
                {/* 轴孔镂空：透出卡片背景，悬停或使用中的底色下也不会出现一个白点 */}
                <mask id={maskId}>
                    <rect width="100" height="100" fill="#fff" />
                    <circle cx="50" cy="50" r="12" fill="#000" />
                </mask>
            </defs>

            {/* 进度轨道：未绑定耗材时为点状虚线 */}
            {progress == null ? (
                <circle
                    cx="50" cy="50" r={RING_RADIUS}
                    fill="none"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeDasharray="0.1 4.5"
                    className="stroke-foreground/25"
                />
            ) : (
                <circle cx="50" cy="50" r={RING_RADIUS} fill="none" strokeWidth="5" className="stroke-foreground/10" />
            )}
            {progress != null && progress > 0 && (
                <g transform="rotate(-90 50 50)">
                    {extreme && (
                        <circle
                            cx="50" cy="50" r={RING_RADIUS}
                            fill="none"
                            strokeWidth="6.5"
                            strokeLinecap="round"
                            strokeDasharray={`${(RING_CIRCUMFERENCE * progress) / 100} ${RING_CIRCUMFERENCE}`}
                            className="stroke-foreground/25"
                        />
                    )}
                    <circle
                        cx="50" cy="50" r={RING_RADIUS}
                        fill="none"
                        stroke={color || 'currentColor'}
                        strokeWidth="5"
                        strokeLinecap="round"
                        strokeDasharray={`${(RING_CIRCUMFERENCE * progress) / 100} ${RING_CIRCUMFERENCE}`}
                    />
                </g>
            )}

            {hasFilament ? (
                <g mask={`url(#${maskId})`}>
                    {/* 缠绕的耗材：平面着色 + 同心缠绕线，避免立体高光显得像球 */}
                    <circle cx="50" cy="50" r="36" fill={color} />
                    {[32, 28, 24, 20].map(r => (
                        <circle
                            key={r}
                            cx="50" cy="50" r={r}
                            fill="none"
                            stroke={light ? '#000' : '#fff'}
                            strokeOpacity={light ? 0.08 : luminance != null && luminance < 50 ? 0.1 : 0.16}
                            strokeWidth="0.7"
                        />
                    ))}
                    {/* 料盘芯：轴孔外一圈略深的环 */}
                    <circle cx="50" cy="50" r="16" fill="#000" fillOpacity={light ? 0.08 : 0.18} />
                    <circle cx="50" cy="50" r="36" fill="none" strokeWidth="1" className="stroke-foreground/15" />
                </g>
            ) : (
                <circle
                    cx="50" cy="50" r="36"
                    strokeWidth="1"
                    strokeDasharray="3 3"
                    mask={`url(#${maskId})`}
                    className="fill-foreground/[0.04] stroke-foreground/15"
                />
            )}

            {/* 料盘轴心 */}
            <circle cx="50" cy="50" r="12" fill="none" strokeWidth="1" className="stroke-foreground/15" />
        </svg>
    )
}

type AmsSlotCardProps = {
    ams: API.AmsVO
    slot: API.AmsSlotsVO
    active: boolean
    /** AMS 3H/3P 交错布局使用的窄卡片 */
    compact?: boolean
    style?: CSSProperties
    onClick: () => void
}

export function AmsSlotCard({ ams, slot, active, compact = false, style, onClick }: AmsSlotCardProps) {
    const state = getSlotState(slot)
    const spool = slot.spool
    const color = formatColor(state === 'bound' ? (spool?.color || slot.trayColor) : slot.trayColor)
    const percent = spool?.remainingPercentage != null ? Math.round(spool.remainingPercentage) : undefined
    const weight = spool?.remainingWeight != null ? Math.round(spool.remainingWeight) : undefined
    const low = state === 'bound' && percent != null && percent < LOW_REMAINING_PERCENT
    const slotName = getSlotDisplayName(ams.amsNo, slot.slotNo)

    const material = slot.trayType || spool?.materialType
        || (state === 'empty' ? (slot.presence ? trayPresenceLabel[slot.presence] : '空槽') : state === 'reading' ? '读取中' : '未知材质')
    const subtitle = state === 'bound'
        ? (spool?.name || spool?.brand || '已绑定耗材')
        : state === 'unbound' ? '未绑定耗材' : ''

    return (
        <button
            type="button"
            onClick={onClick}
            style={style}
            aria-label={`${slotName} ${material}${active ? '，使用中' : ''}`}
            className={cn(
                'group relative flex min-w-0 cursor-pointer flex-col rounded-xl text-left transition-colors duration-200',
                'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                compact ? 'p-1.5 sm:p-2' : 'p-2 sm:p-3',
                active ? 'bg-muted' : 'hover:bg-muted/60',
            )}
        >
            {/* 顶栏：槽位编号 + 状态 */}
            <div className="flex items-center justify-between gap-1">
                <span
                    className={cn(
                        'rounded-md px-1.5 py-px font-mono text-[11px] font-semibold leading-4 tracking-tight',
                        active ? 'bg-primary text-primary-foreground' : 'bg-foreground/[0.06] text-muted-foreground',
                    )}
                >
                    {slotName}
                </span>
                {active ? (
                    <span className="flex items-center gap-1 text-[10px] font-medium text-emerald-600 dark:text-emerald-400">
                        <span className="relative flex size-1.5">
                            <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-500 opacity-75 motion-reduce:animate-none" />
                            <span className="relative inline-flex size-1.5 rounded-full bg-emerald-500" />
                        </span>
                        <span className={cn(compact ? 'hidden' : 'hidden sm:inline')}>使用中</span>
                    </span>
                ) : state === 'reading' ? (
                    <Loader2 size={12} className="animate-spin text-muted-foreground" />
                ) : state === 'unbound' ? (
                    <Link2Off size={12} className="text-muted-foreground/70" />
                ) : null}
            </div>

            {/* 料盘 */}
            <div
                className={cn(
                    'mx-auto aspect-square w-full transition-transform duration-300 group-hover:scale-[1.03]',
                    compact ? 'my-1.5 max-w-16 sm:max-w-[72px]' : 'my-2 max-w-[68px] sm:my-3 sm:max-w-[88px]',
                    state === 'empty' && 'opacity-70',
                )}
            >
                <SpoolGraphic state={state} color={color} percent={percent} />
            </div>

            {/* 材质 / 耗材名 / 余量 */}
            <div className="mt-auto min-w-0 space-y-0.5 text-center">
                <p
                    className={cn(
                        'truncate text-xs font-semibold leading-4',
                        state === 'empty' || state === 'reading' ? 'font-medium text-muted-foreground' : 'text-foreground',
                    )}
                    title={material}
                >
                    {material}
                </p>
                {!compact && (
                    <p className="truncate text-[11px] leading-4 text-muted-foreground" title={subtitle || undefined}>
                        {subtitle || ' '}
                    </p>
                )}
                <p
                    className={cn(
                        'truncate text-[11px] font-medium leading-4 tabular-nums',
                        low ? 'text-amber-600 dark:text-amber-400' : 'text-muted-foreground',
                    )}
                >
                    {state === 'bound' ? (weight != null ? `${weight}g` : '--') : '\u00a0'}
                </p>
            </div>
        </button>
    )
}
