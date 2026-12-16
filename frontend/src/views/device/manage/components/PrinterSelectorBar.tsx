import { useMemo } from 'react'
import { Info, Loader2, RefreshCw, Zap } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Combobox, type ComboboxOption } from '@/components/ui/combobox'
import { cn } from '@/lib/utils'
import { getPrinterImage } from '../printerImages'

const CONNECTION_META: Record<number, { label: string, dot: string, text: string, bg: string }> = {
    0: { label: '未连接', dot: 'bg-muted-foreground/50', text: 'text-muted-foreground', bg: 'bg-muted' },
    1: { label: '局域网在线', dot: 'bg-emerald-500', text: 'text-emerald-700 dark:text-emerald-400', bg: 'bg-emerald-500/10' },
    2: { label: '云端在线', dot: 'bg-sky-500', text: 'text-sky-700 dark:text-sky-400', bg: 'bg-sky-500/10' },
}

function PrinterThumb({ model, className }: { model?: string, className?: string }) {
    return (
        <span className={cn('flex shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted/70', className)}>
            <img src={getPrinterImage(model)} alt="" className="h-[86%] w-[86%] object-contain" draggable={false} />
        </span>
    )
}

type PrinterSelectorBarProps = {
    printers: API.DeviceSimpleVO[]
    selectedId?: number
    /** 当前打印机实时上报的型号，优先于列表中的型号 */
    selectedModel?: string
    mqttStatus: number
    refreshLoading: boolean
    connectLoading: boolean
    onChange: (value: string) => void
    onRefresh: () => void
    onConnect: () => void
    onShowDetail: () => void
}

export function PrinterSelectorBar({
    printers,
    selectedId,
    selectedModel,
    mqttStatus,
    refreshLoading,
    connectLoading,
    onChange,
    onRefresh,
    onConnect,
    onShowDetail,
}: PrinterSelectorBarProps) {
    const selected = printers.find(p => p.id === selectedId)
    const model = selectedModel || selected?.model
    const connection = CONNECTION_META[mqttStatus] ?? CONNECTION_META[0]

    const options = useMemo<ComboboxOption[]>(() => printers.map(p => {
        const label = p.name || `打印机-${p.id}`
        return {
            label,
            value: String(p.id),
            renderOption: (
                <span className="flex min-w-0 items-center gap-2.5">
                    <PrinterThumb model={p.model} className="size-8 rounded-md" />
                    <span className="min-w-0">
                        <span className="block truncate text-sm">{label}</span>
                        {p.model && <span className="block truncate text-xs text-muted-foreground">{p.model}</span>}
                    </span>
                </span>
            ),
            renderValue: label,
        }
    }), [printers])

    return (
        <div className="flex flex-col gap-3 rounded-xl border bg-card p-3 text-card-foreground shadow-xs sm:flex-row sm:items-center sm:gap-4 sm:p-4">
            {/* 打印机切换：下方状态卡已有大图，这里只保留文字，缩略图仅用于下拉列表区分机器 */}
            <div className="min-w-0 flex-1">
                <Combobox
                    options={options}
                    value={selectedId ? String(selectedId) : ''}
                    onChange={onChange}
                    placeholder="请选择打印机"
                    searchPlaceholder="搜索打印机..."
                    emptyText="未找到打印机"
                    className="-ml-2 h-8 w-auto max-w-full justify-start gap-1.5 border-transparent bg-transparent px-2 text-base font-semibold shadow-none hover:bg-muted has-[>svg]:px-2 dark:border-transparent dark:bg-transparent dark:hover:bg-muted sm:min-w-56"
                />
                <p className="truncate text-xs text-muted-foreground">
                    {selected ? [model, `共 ${printers.length} 台打印机`].filter(Boolean).join(' · ') : `共 ${printers.length} 台打印机`}
                </p>
            </div>

            {/* 连接状态 + 操作 */}
            <div className="flex items-center justify-between gap-2 border-t border-border/50 pt-3 sm:justify-end sm:border-t-0 sm:pt-0">
                {selected ? (
                    <div className="flex items-center gap-1.5">
                        <span className={cn('inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs font-medium', connection.bg, connection.text)}>
                            <span className={cn('size-1.5 rounded-full', connection.dot)} />
                            {connection.label}
                        </span>
                        {mqttStatus === 0 && (
                            <Button size="sm" variant="outline" onClick={onConnect} disabled={connectLoading} className="h-7 cursor-pointer px-2.5 text-xs">
                                {connectLoading ? <Loader2 className="size-3 animate-spin" /> : <Zap className="size-3" />}
                                连接
                            </Button>
                        )}
                    </div>
                ) : <span />}

                <div className="flex items-center gap-2">
                    <Button
                        variant="outline"
                        size="sm"
                        disabled={!selected?.deviceId || refreshLoading}
                        onClick={onRefresh}
                        className="h-8 cursor-pointer"
                        title="重新向打印机请求完整状态"
                    >
                        {refreshLoading ? <Loader2 className="size-3.5 animate-spin" /> : <RefreshCw className="size-3.5" />}
                        强制刷新
                    </Button>
                    <Button variant="outline" size="sm" disabled={!selected} onClick={onShowDetail} className="h-8 cursor-pointer">
                        <Info className="size-3.5" />
                        详情
                    </Button>
                </div>
            </div>
        </div>
    )
}
