import { useMemo } from 'react'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import {
    getPrinterStatusMeta,
    statusGroupMeta,
    statusGroupOrder,
    type StatusGroup,
} from './homeUtils'

interface FleetPulseProps {
    summaryData?: API.HomeVO
    loading?: boolean
    compact?: boolean
}

function formatHours(v?: number | null) {
    if (v == null || Number.isNaN(Number(v))) return { value: '--', unit: '' }
    const h = Number(v)
    const r = h % 1 === 0 ? h.toFixed(0) : h.toFixed(1)
    return { value: r.replace(/\.0$/, ''), unit: 'h' }
}

function formatWeight(v?: number | null) {
    if (v == null || Number.isNaN(Number(v))) return { value: '--', unit: '' }
    const w = Number(v)
    if (w >= 1000) return { value: Number((w / 1000).toFixed(1)).toString(), unit: 'kg' }
    return { value: Number(w.toFixed(0)).toLocaleString(), unit: 'g' }
}

function formatCount(v?: number | null) {
    if (v == null) return { value: '--', unit: '' }
    return { value: v.toLocaleString(), unit: '次' }
}

/**
 * 顶部「脉搏」条：左侧是打印机集群状态分布，右侧是本周三项关键指标。
 * 一张卡片承载全部汇总数字，避免多张同质化指标卡片抢占首屏。
 */
export default function FleetPulse({ summaryData, loading, compact }: FleetPulseProps) {
    const printers = useMemo(() => summaryData?.printers ?? [], [summaryData?.printers])

    const groupCounts = useMemo(() => {
        const counts: Record<StatusGroup, number> = { active: 0, attention: 0, ready: 0, offline: 0 }
        printers.forEach((p) => {
            counts[getPrinterStatusMeta(p.status).group] += 1
        })
        return counts
    }, [printers])

    const total = printers.length
    const activeCount = groupCounts.active
    // 只有一台（或没有）打印机时，集群分布没有信息量，整块隐藏，只留本周指标
    const showFleet = total >= 2

    const stats = [
        { key: 'time', label: '本周打印时长', ...formatHours(summaryData?.weeklyUsedTime) },
        { key: 'prints', label: '本周成功打印', ...formatCount(summaryData?.successfulPrints) },
        { key: 'weight', label: '本周耗材消耗', ...formatWeight(summaryData?.totalUsedSpoolsWeight) },
    ]

    return (
        <section
            aria-label="概况"
            className={cn(
                'grid overflow-hidden rounded-xl border bg-card text-card-foreground shadow-xs',
                compact || !showFleet ? 'grid-cols-3' : 'grid-cols-[minmax(0,1.5fr)_repeat(3,minmax(0,1fr))]',
            )}
        >
            {/* 集群状态 */}
            {showFleet && (
                <div className={cn('flex flex-col gap-3', compact ? 'col-span-3 border-b p-4' : 'border-r p-5')}>
                    <span className="text-xs font-medium text-muted-foreground">打印机集群</span>

                    {loading ? (
                        <>
                            <Skeleton className="h-8 w-32" />
                            <Skeleton className="h-2 w-full" />
                        </>
                    ) : (
                        <>
                            <div className="flex items-baseline gap-2">
                                <span className={cn('font-semibold tabular-nums tracking-tight', compact ? 'text-2xl' : 'text-3xl')}>
                                    {activeCount}
                                </span>
                                <span className="text-sm text-muted-foreground tabular-nums">
                                    / {total} 台工作中
                                </span>
                            </div>

                            {/* 分段状态条 */}
                            <div className="flex h-2 w-full gap-0.5 overflow-hidden rounded-full bg-muted" data-keep-round>
                                {total > 0 && statusGroupOrder.map((group) => {
                                    const count = groupCounts[group]
                                    if (!count) return null
                                    return (
                                        <div
                                            key={group}
                                            className="h-full transition-all duration-500 first:rounded-l-full last:rounded-r-full"
                                            style={{
                                                width: `${(count / total) * 100}%`,
                                                backgroundColor: statusGroupMeta[group].color,
                                            }}
                                            title={`${statusGroupMeta[group].label} ${count} 台`}
                                        />
                                    )
                                })}
                            </div>

                            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                                {statusGroupOrder.map((group) => {
                                    const count = groupCounts[group]
                                    return (
                                        <span
                                            key={group}
                                            className={cn(
                                                'inline-flex items-center gap-1.5 text-xs tabular-nums',
                                                count ? 'text-foreground' : 'text-muted-foreground/60',
                                            )}
                                        >
                                            <span
                                                className="h-2 w-2 rounded-full"
                                                data-keep-round
                                                style={{ backgroundColor: statusGroupMeta[group].color, opacity: count ? 1 : 0.35 }}
                                            />
                                            {statusGroupMeta[group].label}
                                            <span className="font-medium">{count}</span>
                                        </span>
                                    )
                                })}
                            </div>
                        </>
                    )}
                </div>
            )}

            {/* 本周指标 */}
            {stats.map((stat, index) => (
                <div
                    key={stat.key}
                    className={cn(
                        'flex min-w-0 flex-col justify-between gap-2',
                        compact ? 'p-3.5' : 'p-5',
                        index < stats.length - 1 && 'border-r',
                    )}
                >
                    <span className={cn('font-medium text-muted-foreground', compact ? 'text-[11px]' : 'text-xs')}>
                        {stat.label}
                    </span>
                    {loading ? (
                        <Skeleton className={compact ? 'h-6 w-12' : 'h-8 w-20'} />
                    ) : (
                        <div className="flex items-baseline gap-0.5">
                            <span
                                className={cn(
                                    'font-semibold tabular-nums tracking-tight',
                                    compact ? 'text-xl' : 'text-3xl',
                                    stat.value === '--' && 'text-muted-foreground',
                                )}
                            >
                                {stat.value}
                            </span>
                            {stat.unit && (
                                <span className={cn('font-medium text-muted-foreground', compact ? 'text-xs' : 'text-sm')}>
                                    {stat.unit}
                                </span>
                            )}
                        </div>
                    )}
                    {!compact && <span className="text-[11px] text-muted-foreground/80">近 7 日累计</span>}
                </div>
            ))}
        </section>
    )
}
