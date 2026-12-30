import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import {
    Thermometer,
    Droplets,
    Link2,
    Flame,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { listPrinters, getCompleteInfo, getPrinterPower, switchChamberLight, switchChamberLight2 } from '@/api/device'
import { getPrinter } from '@/api/printer'
import { connect, refresh } from '@/api/bambuMqtt'
import { useLoginUserStore } from '@/stores/useLoginUserStore'
import { useLiveRefresh } from '@/hooks/useLiveRefresh'
import { usePageRefresh } from '@/hooks/usePageRefresh'
import { useDeviceStore } from '@/stores/useDeviceStore'
import { showRequestError } from '@/request'
import { HmsErrorDialog } from './components/HmsErrorDialog'
import { PrinterStatusCard } from './components/PrinterStatusCard'
import { PrinterDetailDialog } from './components/PrinterDetailDialog'
import { AmsEntityDialog } from './components/AmsEntityDialog'
import { SlotWorkflowDialogs } from './components/SlotWorkflowDialogs'
import { AmsSlotCard } from './components/AmsSlotCard'
import { PrinterSelectorBar } from './components/PrinterSelectorBar'
import { getRackColumnCount, getRackSlotPlacement, getSlotDisplayName, isAmsRack } from './deviceManage.utils'
import { sortHmsErrors } from './hms'
import { getPrinterImage } from './printerImages'

const cardBase = 'rounded-xl border bg-card text-card-foreground shadow-xs'

const getErrorMessage = (error: unknown, fallback: string) => {
    if (error instanceof Error && error.message) return error.message
    return fallback
}

/* ── Helpers ── */
const formatTemp = (t?: string) => {
    if (!t) return '-';
    const v = `${t}`.trim();
    if (!v) return '-';
    if (/[°℃]/.test(v)) return v;
    return `${v}°C`
}
const formatHumidity = (h?: string) => {
    if (!h) return '-';
    const v = `${h}`.trim();
    if (!v) return '-';
    if (/%/.test(v)) return v;
    return `${v}%`
}

const isSlotActive = (ams: API.AmsVO, slot: API.AmsSlotsVO) => {
    const t = ams.trayNow;
    if (t == null || t === 255) return false
    if (ams.amsNo === 254 || ams.amsNo === 255) return t === 0
    return slot.slotNo === t
}

const getCurrentSlotInfo = (ams: API.AmsVO) => {
    const t = ams.trayNow;
    if (t === null || t === 255) return '无'
    return getSlotDisplayName(ams.amsNo, t)
}

const formatRemainingTime = (minutes?: number) => {
    if (!minutes || minutes <= 0) return null
    const h = Math.floor(minutes / 60);
    const m = minutes % 60
    return h > 0 ? `${h}小时${m}分钟` : `${m}分钟`
}

export default function DeviceManageView() {
    const [searchParams, setSearchParams] = useSearchParams()
    const loginUserStore = useLoginUserStore()
    const isMobile = useDeviceStore((s) => s.isMobile)
    const isIntranet = loginUserStore.loginUser?.isIntranet === true
    const initRef = useRef(false)
    const latestPrinterIdRef = useRef<number | undefined>(undefined)

    /* ── State ── */
    const [loading, setLoading] = useState(false)
    const [error, setError] = useState<string | null>(null)
    const [printers, setPrinters] = useState<API.DeviceSimpleVO[]>([])
    const [selectedId, setSelectedId] = useState<number | undefined>()
    const [completeInfo, setCompleteInfo] = useState<API.DeviceCompleteVO | null>(null)
    const [powerInfo, setPowerInfo] = useState<API.HomeAssistantEntityStateVO | null>(null)
    const [detailLoading, setDetailLoading] = useState(false)

    /* MQTT */
    const [connectLoading, setConnectLoading] = useState(false)
    const [refreshLoading, setRefreshLoading] = useState(false)

    /* Printer detail modal */
    const [detailOpen, setDetailOpen] = useState(false)

    /* AMS entity modal */
    const [amsEntityOpen, setAmsEntityOpen] = useState(false)
    const [editingAms, setEditingAms] = useState<API.AmsVO | null>(null)

    /* Slot detail modal */
    const [slotOpen, setSlotOpen] = useState(false)
    const [currentAms, setCurrentAms] = useState<API.AmsVO | null>(null)
    const [currentSlot, setCurrentSlot] = useState<API.AmsSlotsVO | null>(null)
    const [videoDialogOpen, setVideoDialogOpen] = useState(false)
    const [hmsOpen, setHmsOpen] = useState(false)

    /* ── Computed ── */
    const selectedPrinter = useMemo(() => printers.find(p => p.id === selectedId) ?? null, [printers, selectedId])
    const amsList = useMemo(() => completeInfo?.amsList ?? [], [completeInfo])
    const printerModel = completeInfo?.status?.model ?? selectedPrinter?.model
    const hasToolRack = printerModel === 'H3C' || printerModel === 'P3C' || completeInfo?.deviceWritesSupported === false
    const mqttStatus = completeInfo?.mqttConnectStatus ?? 0
    const hmsErrors = useMemo(() => sortHmsErrors(completeInfo?.hmsErrors ?? []), [completeInfo?.hmsErrors])
    const printerImageUrl = useMemo(
        () => getPrinterImage(printerModel, completeInfo?.chamberLight === 'on' || completeInfo?.chamberLight2 === 'on'),
        [printerModel, completeInfo?.chamberLight, completeInfo?.chamberLight2],
    )

    /* ── Fetchers ── */
    /** 返回是否成功读取。后台刷新失败时不提示，由调用方决定 */
    const loadDetail = useCallback(async (pid: number, background = false) => {
        latestPrinterIdRef.current = pid
        if (!background) setDetailLoading(true)
        try {
            const res = await getCompleteInfo({ deviceId: pid })
            // 等待期间已切换到其他打印机
            if (latestPrinterIdRef.current !== pid) return true
            const nextInfo = res.data.data ?? { amsList: [], mqttConnectStatus: 0, lastUpdateTime: Date.now() }
            setCompleteInfo(nextInfo)
            if (!background && isIntranet) {
                setPowerInfo(nextInfo.power ?? null)
            }
            return true
        } catch {
            // 后台刷新失败时保留当前内容，手机刚切回前台时网络常常还没恢复
            if (background || latestPrinterIdRef.current !== pid) return false
            setCompleteInfo({ amsList: [], mqttConnectStatus: 0, lastUpdateTime: Date.now() })
            if (isIntranet) {
                setPowerInfo(null)
            }
            return false
        } finally {
            if (!background && latestPrinterIdRef.current === pid) setDetailLoading(false)
        }
    }, [isIntranet])

    const loadPrinterList = useCallback(async () => {
        setLoading(true);
        setError(null)
        try {
            const res = await listPrinters()
            const list = res.data.data ?? []
            setPrinters(list)
            const routeId = Number(searchParams.get('printerId') || searchParams.get('id'))
            const targetId = list.some(p => p.id === routeId) ? routeId : list[0]?.id
            if (targetId) {
                setSelectedId(targetId);
                return await loadDetail(targetId)
            }
            return true
        } catch (error) {
            setError(getErrorMessage(error, '加载失败'))
            return false
        } finally {
            setLoading(false)
        }
    }, [searchParams, loadDetail])

    useEffect(() => {
        if (!initRef.current) {
            initRef.current = true;
            loginUserStore.fetchLoginUser().catch(() => {
            });
            loadPrinterList()
        }
    }, [loadPrinterList, loginUserStore])

    useEffect(() => {
        if (!printers.length) return
        const routeId = Number(searchParams.get('printerId') || searchParams.get('id'))
        if (!routeId || Number.isNaN(routeId)) return
        if (!printers.some((printer) => printer.id === routeId)) return
        if (selectedId === routeId) return

        setSelectedId(routeId)
        loadDetail(routeId)
    }, [searchParams, printers, selectedId, loadDetail])

    useEffect(() => {
        if (!completeInfo || !selectedId) return
        if (searchParams.get('open') !== 'slot') return

        const routePrinterId = Number(searchParams.get('printerId') || searchParams.get('id'))
        const routeAmsId = Number(searchParams.get('amsId'))
        const routeSlotNo = Number(searchParams.get('slotNo'))

        if (
            Number.isNaN(routePrinterId) ||
            Number.isNaN(routeAmsId) ||
            Number.isNaN(routeSlotNo) ||
            routePrinterId !== selectedId
        ) {
            return
        }

        for (const ams of completeInfo.amsList ?? []) {
            if (Number(ams.id) !== routeAmsId) continue
            const matchedSlot = ams.slots?.find((slot: API.AmsSlotsVO) => Number(slot.slotNo) === routeSlotNo)
            if (!matchedSlot) continue

            setCurrentAms(ams)
            setCurrentSlot(matchedSlot)
            setSlotOpen(true)
            return
        }
    }, [completeInfo, searchParams, selectedId])

    usePageRefresh(async () => {
        const succeeded = selectedId ? await loadDetail(selectedId, true) : await loadPrinterList()
        if (!succeeded) toast.error('刷新失败，请检查网络后重试')
        return succeeded
    })

    useLiveRefresh(
        'deviceManageView',
        async () => {
            if (selectedId) await loadDetail(selectedId, true)
        },
        { accepts: (deviceId) => deviceId === selectedPrinter?.deviceId },
    )

    useEffect(() => {
        if (!isIntranet) {
            setPowerInfo(null)
            return
        }
        if (!selectedId) {
            setPowerInfo(null)
            return
        }

        let cancelled = false
        let timer: number | null = null
        let pollingStopped = false

        const getCurrentPowerEntityId = async () => {
            const res = await getPrinter({ id: selectedId })
            return res.data.data?.powerEntityId?.trim() ?? ''
        }

        const tick = async () => {
            if (pollingStopped) return
            if (document.visibilityState !== 'visible') return
            try {
                const res = await getPrinterPower({ printerId: selectedId })
                if (!cancelled) {
                    setPowerInfo(res.data.data ?? null)
                }
            } catch {
                pollingStopped = true
                if (timer !== null) {
                    window.clearInterval(timer)
                    timer = null
                }
                if (!cancelled) {
                    setPowerInfo(null)
                }
            }
        }

        const startPolling = async () => {
            if (timer !== null || pollingStopped) return
            try {
                const powerEntityId = await getCurrentPowerEntityId()
                if (!powerEntityId) {
                    if (!cancelled) {
                        setPowerInfo(null)
                    }
                    return
                }

                await tick()
                if (cancelled || pollingStopped) return

                timer = window.setInterval(() => {
                    void tick()
                }, 5000)
            } catch {
                if (!cancelled) {
                    setPowerInfo(null)
                }
            }
        }

        void startPolling()

        const handleVisibilityChange = () => {
            if (document.visibilityState === 'visible') {
                if (timer !== null) {
                    void tick()
                    return
                }
                void startPolling()
            }
        }

        document.addEventListener('visibilitychange', handleVisibilityChange)

        return () => {
            cancelled = true
            if (timer !== null) {
                window.clearInterval(timer)
            }
            document.removeEventListener('visibilitychange', handleVisibilityChange)
        }
    }, [isIntranet, selectedId])

    /* ── Handlers ── */
    const handlePrinterChange = (val: string) => {
        if (!val) return
        const id = Number(val);
        if (!id || Number.isNaN(id)) return
        setSelectedId(id);
        setSearchParams({ printerId: String(id) }, { replace: true })
        loadDetail(id)
    }

    const handleForceRefresh = async () => {
        if (!selectedPrinter?.deviceId) return
        setRefreshLoading(true)
        try {
            await refresh({ deviceId: selectedPrinter.deviceId });
            toast.success('强制刷新成功');
            if (selectedId) {
                await loadDetail(selectedId, true)
            }
        } catch (error) {
            showRequestError(error, '强制刷新失败')
        } finally {
            setRefreshLoading(false)
        }
    }

    const handleConnectMqtt = async () => {
        if (!selectedId || !selectedPrinter?.deviceId) return
        setConnectLoading(true)
        try {
            await connect({ deviceId: selectedPrinter.deviceId })
            toast.success('MQTT 连接请求已发送', {
                description: '设备正在尝试重新连接，请稍候查看状态更新'
            })
            await loadDetail(selectedId)
        } catch (error) {
            const message = error instanceof Error ? error.message : undefined
            toast.error('MQTT 连接失败', {
                description: message || '请检查设备网络或稍后重试'
            })
        } finally {
            setConnectLoading(false)
        }
    }

    const handleLightChanged = async (type: 'chamberLight' | 'chamberLight2') => {
        if (!selectedId || !selectedPrinter?.deviceId || !completeInfo) return

        // Determine the target state (toggle whatever is current, fallback to 'on' if undefined)
        const currentState = type === 'chamberLight' ? completeInfo.chamberLight : completeInfo.chamberLight2
        const targetState = currentState === 'on' ? 'off' : 'on'

        try {
            if (type === 'chamberLight') {
                await switchChamberLight({ deviceId: selectedPrinter.deviceId }, { chamberLight: targetState })
            } else {
                await switchChamberLight2({ deviceId: selectedPrinter.deviceId }, { chamberLight2: targetState })
            }
            toast.success('灯光指令已发送', {
                description: `正在尝试将${type === 'chamberLight' ? '主' : '副'}仓灯切换为 ${targetState === 'on' ? '开启' : '关闭'}`
            })
        } catch (error) {
            const message = error instanceof Error ? error.message : undefined
            toast.error('灯光切换失败', {
                description: message || '请检查设备连接后重试'
            })
        }
    }

    /* Printer detail modal */
    const showPrinterDetail = () => {
        if (selectedPrinter?.id) setDetailOpen(true)
    }

    /* AMS entity config */
    const openAmsEntityModal = (ams: API.AmsVO) => {
        setEditingAms(ams)
        setAmsEntityOpen(true)
    }

    const handleAmsEntityOpenChange = (open: boolean) => {
        setAmsEntityOpen(open)
        if (!open) setEditingAms(null)
    }

    /* Slot detail */
    const showSlotDetail = (ams: API.AmsVO, slot: API.AmsSlotsVO) => {
        setCurrentAms(ams);
        setCurrentSlot(slot);
        setSlotOpen(true)
    }

    const renderSlotCard = (ams: API.AmsVO, slot: API.AmsSlotsVO, compact = false, style?: CSSProperties) => (
        <AmsSlotCard
            key={slot.slotNo}
            ams={ams}
            slot={slot}
            active={isSlotActive(ams, slot)}
            compact={compact}
            style={style}
            onClick={() => showSlotDetail(ams, slot)}
        />
    )

    const handleSlotDialogOpenChange = useCallback((open: boolean) => {
        setSlotOpen(open)

        if (open) return

        if (searchParams.get('open') !== 'slot') return

        const nextParams = new URLSearchParams(searchParams)
        nextParams.delete('open')
        nextParams.delete('amsId')
        nextParams.delete('slotNo')
        if (selectedId) {
            nextParams.set('printerId', String(selectedId))
            nextParams.delete('id')
        }
        setSearchParams(nextParams, { replace: true })
    }, [searchParams, selectedId, setSearchParams])

    /* ── Render ── */
    const pageClassName = isMobile ? 'space-y-4' : 'space-y-6 p-6'
    const titleRowClassName = isMobile
        ? 'flex min-h-8 items-center justify-between'
        : 'flex items-center justify-between'
    const titleClassName = `font-bold tracking-tight text-foreground ${isMobile ? 'text-xl' : 'text-2xl'}`

    if (loading) return (
        <div className={pageClassName}>
            <div className={titleRowClassName}>
                <h1 className={titleClassName}>设备管理</h1>
            </div>
            <Skeleton className="h-20 w-full rounded-xl" />
            <Skeleton className="h-64 w-full rounded-xl" />
        </div>
    )

    if (error) return (
        <div className="flex flex-col items-center justify-center gap-4 p-12 text-center">
            <p className="text-lg text-destructive">{error}</p>
            <Button onClick={loadPrinterList} className="cursor-pointer">重新加载</Button>
        </div>
    )

    return (
        <div className={pageClassName}>
            <div className={titleRowClassName}>
                <h1 className={titleClassName}>设备管理</h1>
            </div>

            {/* ── Printer selector ── */}
            <PrinterSelectorBar
                printers={printers}
                selectedId={selectedId}
                selectedModel={printerModel}
                mqttStatus={mqttStatus}
                refreshLoading={refreshLoading}
                connectLoading={connectLoading}
                onChange={handlePrinterChange}
                onRefresh={handleForceRefresh}
                onConnect={handleConnectMqtt}
                onShowDetail={showPrinterDetail}
            />

            {/* ── Printer status + AMS ── */}
            {selectedPrinter ? (
                <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
                    {/* Left: Printer status */}
                    <PrinterStatusCard
                        loading={detailLoading}
                        info={completeInfo}
                        printerName={selectedPrinter.name}
                        deviceId={selectedPrinter.deviceId}
                        model={printerModel}
                        imageUrl={printerImageUrl}
                        isIntranet={isIntranet}
                        showLightControls={!hasToolRack}
                        hasSecondLight={!!selectedPrinter.model?.toUpperCase().startsWith('H2')}
                        power={powerInfo}
                        hmsErrors={hmsErrors}
                        videoOpen={videoDialogOpen}
                        onVideoOpenChange={setVideoDialogOpen}
                        onToggleLight={handleLightChanged}
                        onOpenHms={() => setHmsOpen(true)}
                    />

                    {/* Right: AMS */}
                    <div className="space-y-4">
                        {amsList.length === 0 ? (
                            <div className={`${cardBase} flex items-center justify-center p-12`}><p
                                className="text-muted-foreground">暂无 AMS 设备</p></div>
                        ) : amsList.map((ams) => (
                            <div key={ams.amsNo} className={`${cardBase} overflow-hidden`}>
                                {/* AMS header */}
                                <div className="flex items-center justify-between border-b border-border/40 px-4 py-3">
                                    <div className="flex items-center gap-2">
                                        <span className="font-semibold text-sm">{ams.amsName}</span>
                                    </div>
                                    <div className="flex flex-wrap items-center justify-end gap-3 text-xs text-muted-foreground">
                                        {(!ams.amsModel || ams.temperatureEntityId) && (isIntranet ? (
                                            <button
                                                type="button"
                                                className="tap-area flex cursor-pointer items-center gap-1 transition-colors hover:text-foreground"
                                                onClick={() => openAmsEntityModal(ams)}
                                            >
                                                <Thermometer size={12} />
                                                {formatTemp(ams.temperature)}
                                                {ams.temperatureEntityId && <Link2 size={10} className="text-emerald-600" />}
                                            </button>
                                        ) : (
                                            <span className="flex items-center gap-1">
                                                <Thermometer size={12} />
                                                {formatTemp(ams.temperature)}
                                                {ams.temperatureEntityId && <Link2 size={10} className="text-emerald-600" />}
                                            </span>
                                        ))}
                                        {(!ams.amsModel || ams.humidityEntityId) && (isIntranet ? (
                                            <button
                                                type="button"
                                                className="tap-area flex cursor-pointer items-center gap-1 transition-colors hover:text-foreground"
                                                onClick={() => openAmsEntityModal(ams)}
                                            >
                                                <Droplets size={12} />
                                                {formatHumidity(ams.humidity)}
                                                {ams.humidityEntityId && <Link2 size={10} className="text-emerald-600" />}
                                            </button>
                                        ) : (
                                            <span className="flex items-center gap-1">
                                                <Droplets size={12} />
                                                {formatHumidity(ams.humidity)}
                                                {ams.humidityEntityId && <Link2 size={10} className="text-emerald-600" />}
                                            </span>
                                        ))}
                                        {ams.drySetting && ams.drySetting.dryDuration !== -1 && (
                                            isMobile ? (
                                                <span
                                                    className="flex cursor-pointer items-center gap-1 text-orange-500"
                                                    onClick={() => {
                                                        const ds = ams.drySetting!
                                                        const fmtMinutes = (min?: number) => min == null ? '' : min >= 60 ? `${Math.floor(min / 60)}h${min % 60}m` : `${min}m`
                                                        const fmtHours = (hour?: number) => hour == null ? '' : `${hour}h`
                                                        toast.info('烘干中', {
                                                            description: [
                                                                ds.dryFilament && `材料: ${ds.dryFilament}`,
                                                                `温度: ${ds.dryTemperature}°C`,
                                                                `总时长: ${fmtHours(ds.dryDuration)}`,
                                                                ams.dryTime != null && ams.dryTime > 0 && `剩余: ${fmtMinutes(ams.dryTime)}`,
                                                            ].filter(Boolean).join(' · '),
                                                        })
                                                    }}
                                                >
                                                    <Flame size={12} />
                                                    <span>{ams.drySetting.dryTemperature}°C</span>
                                                    {ams.dryTime != null && ams.dryTime > 0 && (
                                                        <span className="text-muted-foreground">
                                                            {ams.dryTime >= 60 ? `${Math.floor(ams.dryTime / 60)}h${ams.dryTime % 60}m` : `${ams.dryTime}m`}
                                                        </span>
                                                    )}
                                                </span>
                                            ) : (
                                                <Tooltip>
                                                    <TooltipTrigger asChild>
                                                        <span className="flex cursor-default items-center gap-1 text-orange-500">
                                                            <Flame size={12} />
                                                            <span>{ams.drySetting.dryTemperature}°C</span>
                                                            {ams.dryTime != null && ams.dryTime > 0 && (
                                                                <span className="text-muted-foreground">
                                                                    {ams.dryTime >= 60 ? `${Math.floor(ams.dryTime / 60)}h${ams.dryTime % 60}m` : `${ams.dryTime}m`}
                                                                </span>
                                                            )}
                                                        </span>
                                                    </TooltipTrigger>
                                                    <TooltipContent>
                                                        <div className="space-y-1 text-xs">
                                                            <p>烘干中</p>
                                                            {ams.drySetting.dryFilament && <p>材料: {ams.drySetting.dryFilament}</p>}
                                                            <p>温度: {ams.drySetting.dryTemperature}°C</p>
                                                            <p>总时长: {ams.drySetting.dryDuration}h</p>
                                                            {ams.dryTime != null && ams.dryTime > 0 && <p>剩余: {ams.dryTime >= 60 ? `${Math.floor(ams.dryTime / 60)}h${ams.dryTime % 60}m` : `${ams.dryTime}m`}</p>}
                                                        </div>
                                                    </TooltipContent>
                                                </Tooltip>
                                            )
                                        )}
                                        <span>使用: <strong
                                            className="text-foreground">{getCurrentSlotInfo(ams)}</strong></span>
                                    </div>
                                </div>
                                {ams.zones?.length ? (
                                    <div className="grid gap-2 border-b border-border/40 px-4 py-3 sm:grid-cols-2">
                                        {ams.zones.map((zone, index) => {
                                            const is3HZone = ams.amsModel === 'AMS 3H' && zone.zoneId != null
                                            const heated = is3HZone && zone.zoneId === 0
                                            const name = is3HZone ? (heated ? '烘干区' : '储料区') : `分区 ${(zone.zoneId ?? index) + 1}`
                                            const slots = zone.zoneSlots?.map(slot => getSlotDisplayName(ams.amsNo, slot)).join('、')
                                            return (
                                                <div key={zone.zoneId ?? `zone-${index}`} className="rounded-lg bg-muted/40 p-2.5 text-xs">
                                                    <p className="font-medium">{name}</p>
                                                    <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-muted-foreground">
                                                        {zone.temp != null && <span className="inline-flex items-center gap-1"><Thermometer size={12} />{formatTemp(zone.temp)}</span>}
                                                        {zone.humidityRaw != null && zone.humidityRaw >= 0 && zone.humidityRaw <= 100 && <span className="inline-flex items-center gap-1"><Droplets size={12} />{zone.humidityRaw}%</span>}
                                                        {heated && zone.dryTime != null && zone.dryTime > 0 && (
                                                            <span className="inline-flex items-center gap-1 text-orange-600 dark:text-orange-400">
                                                                <Flame size={12} />剩余 {formatRemainingTime(zone.dryTime)}
                                                            </span>
                                                        )}
                                                    </div>
                                                    {slots && <p className="mt-1 text-muted-foreground">{slots}</p>}
                                                </div>
                                            )
                                        })}
                                    </div>
                                ) : null}
                                {isAmsRack(ams.amsModel) ? (
                                    <div
                                        className="grid gap-x-1 gap-y-1 p-2 sm:gap-x-2 sm:gap-y-2 sm:p-3"
                                        style={{ gridTemplateColumns: `repeat(${getRackColumnCount(ams.slots)}, minmax(0, 1fr))` }}
                                    >
                                        {ams.slots?.map((slot, index) => renderSlotCard(ams, slot, true, getRackSlotPlacement(slot.slotNo ?? index)))}
                                    </div>
                                ) : (
                                    <div className="grid grid-cols-4 gap-1 p-2 sm:gap-2 sm:p-3">
                                        {ams.slots?.map(slot => renderSlotCard(ams, slot))}
                                    </div>
                                )}
                            </div>
                        ))}
                    </div>
                </div>
            ) : (
                <div className={`${cardBase} flex items-center justify-center p-16`}>
                    <p className="text-muted-foreground">请选择一台打印机查看详细信息</p>
                </div>
            )}

            {/* ═══ MODALS ═══ */}

            <HmsErrorDialog
                open={hmsOpen}
                onOpenChange={setHmsOpen}
                printerName={selectedPrinter?.name}
                errors={hmsErrors}
            />

            <PrinterDetailDialog
                open={detailOpen}
                onOpenChange={setDetailOpen}
                printerId={selectedPrinter?.id}
                isIntranet={isIntranet}
                onChanged={async () => {
                    await loadPrinterList()
                }}
            />

            <AmsEntityDialog
                open={amsEntityOpen}
                onOpenChange={handleAmsEntityOpenChange}
                ams={editingAms}
                onSaved={async () => {
                    if (selectedId) await loadDetail(selectedId, true)
                }}
            />

            <SlotWorkflowDialogs
                open={slotOpen}
                onOpenChange={handleSlotDialogOpenChange}
                ams={currentAms}
                slot={currentSlot}
                printerId={selectedId}
                onReload={async () => {
                    if (selectedId) await loadDetail(selectedId)
                }}
            />
        </div>
    )
}
