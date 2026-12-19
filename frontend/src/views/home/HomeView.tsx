import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import {
    AlertTriangle,
    ArrowRight,
    ArrowUpDown,
    History,
    PackagePlus,
    PrinterIcon,
    RefreshCw,
    ScanLine,
} from 'lucide-react'
import { getHomeSummary } from '@/api/home'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import PrinterSortModal from '@/components/home/PrinterSortModal'
import HomeScanDialog from '@/components/home/HomeScanDialog'
import FleetPulse from '@/components/home/FleetPulse'
import { PrinterCard, PrinterHeroCard, PrinterRow } from '@/components/home/PrinterCard'
import {
    ActivityTabs,
    LowStockList,
    Panel,
    RecentSpoolList,
    UsageTimelineList,
    type ActivityTab,
} from '@/components/home/ActivityPanels'
import { showRequestError } from '@/request'
import { useDeviceStore } from '@/stores/useDeviceStore'
import { cn } from '@/lib/utils'

const WEEKDAYS = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']

function formatToday(date: Date) {
    return `${date.getMonth() + 1}月${date.getDate()}日 ${WEEKDAYS[date.getDay()]}`
}

function formatClock(date: Date) {
    return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

/** 面板右上角的「查看全部」链接 */
function PanelLink({ label, onClick }: { label: string; onClick: () => void }) {
    return (
        <button
            type="button"
            onClick={onClick}
            className="inline-flex shrink-0 items-center gap-0.5 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground"
        >
            {label}
            <ArrowRight size={12} />
        </button>
    )
}

export default function HomeView() {
    const [loading, setLoading] = useState(false)
    const [refreshing, setRefreshing] = useState(false)
    const [summaryData, setSummaryData] = useState<API.HomeVO>()
    const [updatedAt, setUpdatedAt] = useState<Date>()
    const [sortModalOpen, setSortModalOpen] = useState(false)
    const [scanDialogOpen, setScanDialogOpen] = useState(false)
    const [activityTab, setActivityTab] = useState<ActivityTab>('usage')
    const isMobile = useDeviceStore((s) => s.isMobile)
    const navigate = useNavigate()
    const lowStockRef = useRef<HTMLDivElement>(null)
    const activityRef = useRef<HTMLDivElement>(null)

    /** silent 为 true 时保留现有内容，仅在刷新按钮上显示转圈 */
    const fetchData = useCallback(async (silent = false) => {
        if (silent) setRefreshing(true)
        else setLoading(true)
        try {
            const res = await getHomeSummary()
            if (res.data?.data) {
                setSummaryData(res.data.data)
                setUpdatedAt(new Date())
            }
        } catch (error) {
            showRequestError(error, '获取汇总数据失败')
        } finally {
            setLoading(false)
            setRefreshing(false)
        }
    }, [])

    useEffect(() => {
        fetchData()
    }, [fetchData])

    const printers = useMemo(() => summaryData?.printers ?? [], [summaryData?.printers])
    const lowStock = useMemo(() => summaryData?.lowStock ?? [], [summaryData?.lowStock])
    const recentlyAdded = summaryData?.recentlyAdded ?? []
    const usedRecords = summaryData?.last10UsedRecords ?? []

    const goToPrinterDetail = useCallback((printer: API.PrinterHomeSummaryVO) => {
        if (!printer.id) {
            toast.warning('无法定位该设备 ID')
            return
        }
        navigate(`/device/manage?printerId=${printer.id}`)
    }, [navigate])

    const goToSpoolDetail = useCallback((id?: number) => {
        if (id) navigate(`/spool/detail/${id}`)
    }, [navigate])

    const focusLowStock = () => {
        if (isMobile) {
            setActivityTab('lowStock')
            activityRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
        } else {
            lowStockRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' })
        }
    }

    const handleScanResult = useCallback((rawText: string) => {
        const text = rawText.trim()

        if (!text) {
            toast.error('未识别到二维码内容')
            return
        }

        try {
            const url = text.startsWith('/') ? new URL(text, window.location.origin) : new URL(text)

            if (url.pathname === '/ams/slot') {
                const printerId = Number(url.searchParams.get('printerId'))
                const amsId = Number(url.searchParams.get('amsId'))
                const slotNo = Number(url.searchParams.get('slotNo'))

                if (Number.isNaN(printerId) || Number.isNaN(amsId) || Number.isNaN(slotNo)) {
                    toast.error('这不是有效的 AMS 槽位二维码')
                    return
                }

                setScanDialogOpen(false)
                navigate(`/device/manage?printerId=${printerId}&amsId=${amsId}&slotNo=${slotNo}&open=slot`)
                return
            }

            if (url.origin !== window.location.origin) {
                toast.error('仅支持当前站点内的二维码')
                return
            }

            setScanDialogOpen(false)
            navigate(`${url.pathname}${url.search}${url.hash}`)
        } catch {
            toast.error('无法识别该二维码内容')
        }
    }, [navigate])

    /* ─── 页头 ─── */
    const header = (
        <header className={cn('flex gap-3', isMobile ? 'items-center justify-between' : 'items-end justify-between')}>
            <div className="min-w-0">
                <h1 className={cn('font-semibold tracking-tight text-foreground', isMobile ? 'text-xl leading-8' : 'text-2xl')}>
                    概览
                </h1>
                {!isMobile && (
                    <p className="mt-1 text-sm text-muted-foreground tabular-nums">
                        {formatToday(new Date())}
                        {updatedAt && <span className="text-muted-foreground/70"> · 数据更新于 {formatClock(updatedAt)}</span>}
                    </p>
                )}
            </div>
            <div className="flex shrink-0 items-center gap-2">
                {!loading && lowStock.length > 0 && (
                    <button
                        type="button"
                        onClick={focusLowStock}
                        className={cn(
                            'inline-flex h-9 items-center gap-1.5 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 text-xs font-medium text-amber-700 transition-colors hover:bg-amber-500/15 dark:text-amber-300',
                            isMobile && 'h-8 px-2.5',
                        )}
                    >
                        <AlertTriangle size={14} />
                        {isMobile ? lowStock.length : `${lowStock.length} 卷耗材即将用完`}
                    </button>
                )}
                <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    onClick={() => fetchData(true)}
                    disabled={loading || refreshing}
                    aria-label="刷新"
                    title="刷新"
                    className={cn('cursor-pointer', isMobile && 'size-8')}
                >
                    <RefreshCw size={15} className={cn(refreshing && 'animate-spin')} />
                </Button>
                <Button
                    type="button"
                    variant={isMobile ? 'outline' : 'default'}
                    onClick={() => setScanDialogOpen(true)}
                    className={cn('cursor-pointer', isMobile && 'h-8 px-2.5')}
                >
                    <ScanLine size={16} />
                    扫码
                </Button>
            </div>
        </header>
    )

    /* ─── 打印机区块 ─── */
    const printerSection = (
        <section aria-label="打印机">
            <div className="mb-3 flex items-center justify-between gap-3">
                <div className="flex items-baseline gap-2">
                    <h2 className="text-base font-semibold tracking-tight text-foreground">打印机</h2>
                    {!loading && printers.length > 0 && (
                        <span className="text-xs tabular-nums text-muted-foreground">{printers.length} 台</span>
                    )}
                </div>
                <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-7 cursor-pointer gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
                    onClick={() => setSortModalOpen(true)}
                >
                    <ArrowUpDown size={13} />
                    排序
                </Button>
            </div>

            {loading ? (
                <div className={cn('grid gap-3', !isMobile && 'grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3')}>
                    {[1, 2, 3].map((i) => (
                        <div key={i} className="overflow-hidden rounded-xl border bg-card p-4">
                            {isMobile ? (
                                <div className="flex items-center gap-3">
                                    <Skeleton className="h-14 w-14 rounded-lg" />
                                    <div className="flex-1 space-y-2">
                                        <Skeleton className="h-4 w-2/3" />
                                        <Skeleton className="h-3 w-1/3" />
                                    </div>
                                </div>
                            ) : (
                                <>
                                    <Skeleton className="h-4 w-1/2" />
                                    <Skeleton className="mt-4 h-40 w-full" />
                                    <Skeleton className="mt-4 h-6 w-1/3" />
                                </>
                            )}
                        </div>
                    ))}
                </div>
            ) : printers.length === 0 ? (
                <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed bg-card/60 px-6 py-12 text-center">
                    <div className="flex h-11 w-11 items-center justify-center rounded-full bg-muted text-muted-foreground" data-keep-round>
                        <PrinterIcon size={20} />
                    </div>
                    <div>
                        <p className="text-sm font-medium text-foreground">暂无打印机</p>
                        <p className="mt-1 text-xs text-muted-foreground">前往设备管理添加你的第一台打印机</p>
                    </div>
                    <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="mt-1 cursor-pointer"
                        onClick={() => navigate('/device/manage')}
                    >
                        前往管理
                    </Button>
                </div>
            ) : isMobile ? (
                <div className="flex flex-col gap-2.5">
                    {printers.map((printer) => (
                        <PrinterRow key={printer.id} printer={printer} onOpen={goToPrinterDetail} />
                    ))}
                </div>
            ) : printers.length === 1 ? (
                <PrinterHeroCard printer={printers[0]} onOpen={goToPrinterDetail} />
            ) : (
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
                    {printers.map((printer) => (
                        <PrinterCard key={printer.id} printer={printer} onOpen={goToPrinterDetail} />
                    ))}
                </div>
            )}
        </section>
    )

    return (
        <div className={isMobile ? 'min-h-full' : 'min-h-full p-6'}>
            <div className={cn('flex flex-col', isMobile ? 'gap-4' : 'gap-6')}>
                {header}

                <FleetPulse summaryData={summaryData} loading={loading} compact={isMobile} />

                {isMobile ? (
                    <>
                        {printerSection}
                        <div ref={activityRef} className="scroll-mt-4">
                            <h2 className="mb-3 text-base font-semibold tracking-tight text-foreground">耗材动态</h2>
                            <ActivityTabs
                                summaryData={summaryData}
                                loading={loading}
                                tab={activityTab}
                                onTabChange={setActivityTab}
                                onOpenSpool={goToSpoolDetail}
                                onViewAll={(tab) => navigate(tab === 'usage' ? '/record/manage' : '/spool/manage')}
                            />
                        </div>
                    </>
                ) : (
                    <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_340px]">
                        {/* 主列：打印机 + 使用时间线 */}
                        <div className="flex min-w-0 flex-col gap-6">
                            {printerSection}
                            <Panel
                                title="最近使用"
                                icon={<History size={15} />}
                                count={usedRecords.length}
                                action={<PanelLink label="全部记录" onClick={() => navigate('/record/manage')} />}
                            >
                                <UsageTimelineList records={usedRecords} loading={loading} onOpenSpool={goToSpoolDetail} />
                            </Panel>
                        </div>

                        {/* 侧栏：库存预警 + 新入库 */}
                        <aside className="grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-1">
                            <div ref={lowStockRef} className="scroll-mt-24">
                                <Panel
                                    title="库存不足"
                                    icon={<AlertTriangle size={15} />}
                                    count={lowStock.length}
                                    tone={lowStock.length > 0 ? 'warning' : 'default'}
                                    action={<PanelLink label="耗材库" onClick={() => navigate('/spool/manage')} />}
                                    bodyClassName="max-h-[360px] overflow-y-auto themed-scrollbar"
                                >
                                    <LowStockList spools={lowStock} loading={loading} onOpenSpool={goToSpoolDetail} />
                                </Panel>
                            </div>
                            <Panel
                                title="最近添加"
                                icon={<PackagePlus size={15} />}
                                count={recentlyAdded.length}
                                action={<PanelLink label="全部" onClick={() => navigate('/spool/manage')} />}
                            >
                                <RecentSpoolList spools={recentlyAdded} loading={loading} onOpenSpool={goToSpoolDetail} />
                            </Panel>
                        </aside>
                    </div>
                )}
            </div>

            <PrinterSortModal
                open={sortModalOpen}
                onOpenChange={setSortModalOpen}
                onSuccess={() => fetchData(true)}
            />
            <HomeScanDialog
                open={scanDialogOpen}
                onOpenChange={setScanDialogOpen}
                onScanResult={handleScanResult}
            />
        </div>
    )
}
