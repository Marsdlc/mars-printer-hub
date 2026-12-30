import { useCallback, useEffect, useMemo, type ReactNode } from 'react'
import { ArrowRight, History, PackagePlus, PackageCheck } from 'lucide-react'
import { Skeleton } from '@/components/ui/skeleton'
import { SpoolAppearanceTag } from '@/components/spool/SpoolAppearanceTag'
import { useRemoteSpoolConfig } from '@/hooks/useRemoteConfig'
import { formatDate } from '@/utils/dateUtils'
import { cn } from '@/lib/utils'
import MiniSpool from './MiniSpool'
import { formatRelativeTime, getStockColor, getTaskStatusTone } from './homeUtils'

type OpenSpool = (id?: number) => void

/* ───────────────────────── 通用外壳 ───────────────────────── */

interface PanelProps {
    title: string
    icon: ReactNode
    count?: number
    tone?: 'default' | 'warning'
    action?: ReactNode
    className?: string
    bodyClassName?: string
    children: ReactNode
}

export function Panel({ title, icon, count, tone = 'default', action, className, bodyClassName, children }: PanelProps) {
    return (
        <section
            className={cn(
                'flex flex-col overflow-hidden rounded-xl border bg-card text-card-foreground shadow-xs',
                tone === 'warning' && 'border-amber-500/30',
                className,
            )}
        >
            <header
                className={cn(
                    'flex items-center justify-between gap-2 border-b px-4 py-3',
                    tone === 'warning' && 'border-amber-500/20 bg-amber-500/[0.06]',
                )}
            >
                <div className="flex min-w-0 items-center gap-2">
                    <span className={cn('shrink-0', tone === 'warning' ? 'text-amber-500' : 'text-muted-foreground')}>{icon}</span>
                    <h3 className="truncate text-sm font-semibold tracking-tight text-foreground">{title}</h3>
                    {typeof count === 'number' && count > 0 && (
                        <span
                            className={cn(
                                'rounded-md px-1.5 py-0.5 text-[11px] font-medium tabular-nums',
                                tone === 'warning'
                                    ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                                    : 'bg-muted text-muted-foreground',
                            )}
                        >
                            {count}
                        </span>
                    )}
                </div>
                {action}
            </header>
            <div className={cn('flex flex-1 flex-col', bodyClassName)}>{children}</div>
        </section>
    )
}

function ListSkeleton({ rows = 4 }: { rows?: number }) {
    return (
        <div className="space-y-3 p-4">
            {Array.from({ length: rows }, (_, i) => (
                <div key={i} className="flex items-center gap-3">
                    <Skeleton className="h-9 w-9 rounded-lg" />
                    <div className="flex-1 space-y-2">
                        <Skeleton className="h-3.5 w-3/4" />
                        <Skeleton className="h-3 w-1/2" />
                    </div>
                </div>
            ))}
        </div>
    )
}

function EmptyState({ icon, text, sub }: { icon: ReactNode; text: string; sub?: string }) {
    return (
        <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 py-10 text-center">
            <div className="flex h-10 w-10 items-center justify-center rounded-full bg-muted text-muted-foreground" data-keep-round>
                {icon}
            </div>
            <p className="text-sm font-medium text-foreground">{text}</p>
            {sub && <p className="text-xs text-muted-foreground">{sub}</p>}
        </div>
    )
}

const rowBase =
    'flex w-full cursor-pointer items-center gap-3 rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-muted/60 focus-visible:outline-2 focus-visible:outline-ring'

/* ───────────────────────── 最近使用：按天分组的时间线 ───────────────────────── */

function dayKey(time?: string) {
    if (!time) return '更早'
    const d = new Date(time)
    if (Number.isNaN(d.getTime())) return '更早'
    const now = new Date()
    const start = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
    const diff = Math.round((start(now) - start(d)) / 86_400_000)
    if (diff === 0) return '今天'
    if (diff === 1) return '昨天'
    const weekday = ['周日', '周一', '周二', '周三', '周四', '周五', '周六'][d.getDay()]
    return `${d.getMonth() + 1}月${d.getDate()}日 · ${weekday}`
}

interface UsageTimelineProps {
    records: API.SpoolUsedRecordHomeSummaryVO[]
    loading?: boolean
    onOpenSpool: OpenSpool
}

export function UsageTimelineList({ records, loading, onOpenSpool }: UsageTimelineProps) {
    const groups = useMemo(() => {
        const result: { day: string; items: API.SpoolUsedRecordHomeSummaryVO[]; weight: number }[] = []
        records.forEach((r) => {
            const day = dayKey(r.createTime)
            let group = result.find((g) => g.day === day)
            if (!group) {
                group = { day, items: [], weight: 0 }
                result.push(group)
            }
            group.items.push(r)
            group.weight += Number(r.actualWeight) || 0
        })
        return result
    }, [records])

    if (loading) return <ListSkeleton rows={5} />
    if (records.length === 0) {
        return <EmptyState icon={<History size={18} />} text="暂无使用记录" sub="打印任务完成后会自动出现在这里" />
    }

    return (
        <div className="flex flex-col gap-1 p-2">
            {groups.map((group) => (
                <div key={group.day}>
                    <div className="flex items-center justify-between px-2.5 pb-1 pt-2 text-[11px] font-medium text-muted-foreground">
                        <span>{group.day}</span>
                        <span className="tabular-nums">共 {Number(group.weight.toFixed(1))} g</span>
                    </div>
                    <ol className="relative">
                        {group.items.map((item) => (
                            <li key={item.id ?? `${item.spoolId}-${item.createTime}`}>
                                <button type="button" className={rowBase} onClick={() => onOpenSpool(item.spoolId)}>
                                    <div className="relative flex h-11 w-11 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted text-muted-foreground ring-1 ring-border">
                                        {item.coverUrl ? (
                                            <img src={item.coverUrl} alt={item.title || item.spoolName} loading="lazy" className="h-full w-full object-cover" />
                                        ) : (
                                            <History size={16} />
                                        )}
                                    </div>
                                    <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                                        <div className="flex items-center justify-between gap-3">
                                            <span className="truncate text-sm font-medium text-foreground" title={item.title || '-'}>
                                                {item.title || '未命名任务'}
                                            </span>
                                            <span className="shrink-0 text-sm font-semibold tabular-nums text-foreground">
                                                −{item.actualWeight ?? 0}
                                                <span className="ml-0.5 text-[11px] font-medium text-muted-foreground">g</span>
                                            </span>
                                        </div>
                                        <div className="flex items-center justify-between gap-3 text-xs text-muted-foreground">
                                            <span className="min-w-0 truncate" title={item.spoolName}>
                                                {item.spoolName || '-'}
                                                {item.statusText && (
                                                    <span className={cn('ml-1.5', getTaskStatusTone(item.status))}>· {item.statusText}</span>
                                                )}
                                            </span>
                                            <span className="shrink-0 tabular-nums" title={formatDate(item.createTime)}>
                                                {formatRelativeTime(item.createTime)}
                                            </span>
                                        </div>
                                    </div>
                                </button>
                            </li>
                        ))}
                    </ol>
                </div>
            ))}
        </div>
    )
}

/* ───────────────────────── 耗材头像：品牌 LOGO + 颜色角标 ───────────────────────── */

/** 按品牌名查远程耗材配置里的 LOGO，配置未加载或没有匹配时返回空串 */
function useBrandLogo() {
    const { spoolConfig, ensureSpoolConfigLoaded } = useRemoteSpoolConfig()
    useEffect(() => {
        void ensureSpoolConfigLoaded()
    }, [ensureSpoolConfigLoaded])
    return useCallback(
        (brand?: string) => (brand && spoolConfig?.brands.find((b) => b.name === brand)?.logo) || '',
        [spoolConfig],
    )
}

interface SpoolAvatarProps {
    logo: string
    alt?: string
    color?: string
    percent?: number
    ringColor?: string
    className?: string
}

/** 有品牌 LOGO 时显示 LOGO，右下角用小料盘标出耗材颜色；没有 LOGO 时退回料盘图形 */
function SpoolAvatar({ logo, alt, color, percent, ringColor, className }: SpoolAvatarProps) {
    if (!logo) return <MiniSpool color={color} percent={percent} ringColor={ringColor} className={className} />
    return (
        <span className={cn('relative inline-block shrink-0', className)}>
            <span className="flex h-full w-full items-center justify-center overflow-hidden rounded-lg bg-background ring-1 ring-border/60">
                <img src={logo} alt={alt} loading="lazy" className="h-full w-full object-cover" />
            </span>
            <MiniSpool color={color} className="absolute -right-1 -bottom-1 h-4 w-4 rounded-full bg-card ring-2 ring-card" />
        </span>
    )
}

/* ───────────────────────── 库存预警 ───────────────────────── */

interface SpoolListProps {
    spools: API.SpoolHomeSummaryVO[]
    loading?: boolean
    onOpenSpool: OpenSpool
}

export function LowStockList({ spools, loading, onOpenSpool }: SpoolListProps) {
    const getBrandLogo = useBrandLogo()
    if (loading) return <ListSkeleton rows={3} />
    if (spools.length === 0) {
        return <EmptyState icon={<PackageCheck size={18} />} text="库存充足" sub="剩余低于 10% 的耗材会出现在这里" />
    }

    return (
        <div className="flex flex-col gap-0.5 p-2">
            {spools.map((item) => {
                const percent = Math.min(Math.max(item.remainingPercentage ?? 0, 0), 100)
                const color = getStockColor(percent)
                return (
                    <button key={item.id} type="button" className={rowBase} onClick={() => onOpenSpool(item.id)}>
                        <SpoolAvatar
                            logo={getBrandLogo(item.brand)}
                            alt={item.brand}
                            color={item.color}
                            percent={percent}
                            ringColor={color}
                            className="h-10 w-10"
                        />
                        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                            <span className="truncate text-sm font-medium text-foreground" title={item.name}>
                                {item.name}
                            </span>
                            <span className="truncate text-xs text-muted-foreground">
                                {[item.brand, item.materialType].filter(Boolean).join(' · ') || '-'}
                            </span>
                        </div>
                        <div className="flex shrink-0 flex-col items-end gap-0.5">
                            <span className="text-sm font-semibold tabular-nums" style={{ color }}>
                                {item.remainingWeight ?? 0}
                                <span className="ml-0.5 text-[11px] font-medium">g</span>
                            </span>
                            <span className="text-[11px] tabular-nums text-muted-foreground">剩 {percent}%</span>
                        </div>
                    </button>
                )
            })}
        </div>
    )
}

/* ───────────────────────── 最近添加 ───────────────────────── */

export function RecentSpoolList({ spools, loading, onOpenSpool }: SpoolListProps) {
    const getBrandLogo = useBrandLogo()
    if (loading) return <ListSkeleton rows={4} />
    if (spools.length === 0) {
        return <EmptyState icon={<PackagePlus size={18} />} text="暂无新耗材" sub="入库的耗材会显示在这里" />
    }

    return (
        <div className="flex flex-col gap-0.5 p-2">
            {spools.map((item) => (
                <button key={item.id} type="button" className={rowBase} onClick={() => onOpenSpool(item.id)}>
                    <SpoolAvatar logo={getBrandLogo(item.brand)} alt={item.brand} color={item.color} className="h-10 w-10" />
                    <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                        <div className="flex items-center justify-between gap-2">
                            <span className="truncate text-sm font-medium text-foreground" title={item.name}>
                                {item.name}
                            </span>
                            <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground" title={formatDate(item.createTime)}>
                                {formatRelativeTime(item.createTime)}
                            </span>
                        </div>
                        <div className="flex items-center justify-between gap-2">
                            <span className="truncate text-xs text-muted-foreground">
                                {[item.brand, item.materialType].filter(Boolean).join(' · ') || '-'}
                            </span>
                            {item.appearance != null && (
                                <SpoolAppearanceTag appearanceId={item.appearance} className="shrink-0 !px-1.5 !text-[10px]" />
                            )}
                        </div>
                    </div>
                </button>
            ))}
        </div>
    )
}

/* ───────────────────────── 移动端：分段切换 ───────────────────────── */

export type ActivityTab = 'usage' | 'lowStock' | 'recent'

interface ActivityTabsProps {
    summaryData?: API.HomeVO
    loading?: boolean
    tab: ActivityTab
    onTabChange: (tab: ActivityTab) => void
    onOpenSpool: OpenSpool
    onViewAll: (tab: ActivityTab) => void
}

export function ActivityTabs({ summaryData, loading, tab, onTabChange, onOpenSpool, onViewAll }: ActivityTabsProps) {
    const usage = summaryData?.last10UsedRecords ?? []
    const lowStock = summaryData?.lowStock ?? []
    const recent = summaryData?.recentlyAdded ?? []

    const tabs: { key: ActivityTab; label: string; count: number; warn?: boolean }[] = [
        { key: 'usage', label: '最近使用', count: usage.length },
        { key: 'lowStock', label: '库存不足', count: lowStock.length, warn: true },
        { key: 'recent', label: '最近添加', count: recent.length },
    ]

    return (
        <section className="overflow-hidden rounded-xl border bg-card text-card-foreground shadow-xs">
            <div className="flex items-center gap-1 border-b p-1.5" role="tablist" aria-label="耗材动态">
                {tabs.map((t) => {
                    const active = t.key === tab
                    return (
                        <button
                            key={t.key}
                            type="button"
                            role="tab"
                            aria-selected={active}
                            onClick={() => onTabChange(t.key)}
                            className={cn(
                                'flex flex-1 items-center justify-center gap-1.5 rounded-lg px-2 py-2 text-xs max-md:min-h-10 font-medium transition-colors',
                                active ? 'bg-muted text-foreground' : 'text-muted-foreground',
                            )}
                        >
                            {t.label}
                            {t.count > 0 && (
                                <span
                                    className={cn(
                                        'min-w-4 rounded px-1 text-[10px] tabular-nums',
                                        t.warn ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300' : 'bg-foreground/[0.06]',
                                    )}
                                >
                                    {t.count}
                                </span>
                            )}
                        </button>
                    )
                })}
            </div>
            <div role="tabpanel">
                {tab === 'usage' && <UsageTimelineList records={usage} loading={loading} onOpenSpool={onOpenSpool} />}
                {tab === 'lowStock' && <LowStockList spools={lowStock} loading={loading} onOpenSpool={onOpenSpool} />}
                {tab === 'recent' && <RecentSpoolList spools={recent} loading={loading} onOpenSpool={onOpenSpool} />}
            </div>
            <button
                type="button"
                onClick={() => onViewAll(tab)}
                className="flex w-full items-center justify-center gap-1 border-t py-2.5 text-xs max-md:min-h-11 font-medium text-muted-foreground transition-colors active:bg-muted/60"
            >
                {tab === 'usage' ? '查看全部使用记录' : '查看全部耗材'}
                <ArrowRight size={13} />
            </button>
        </section>
    )
}

