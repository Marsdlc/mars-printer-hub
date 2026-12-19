import { useId } from 'react'
import { cn } from '@/lib/utils'
import { getLuminance, normalizeColor } from './homeUtils'

const RING_RADIUS = 44
const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS

interface MiniSpoolProps {
    color?: string
    /** 0-100，传入时外圈绘制剩余量进度环 */
    percent?: number
    /** 进度环颜色，默认跟随耗材颜色 */
    ringColor?: string
    className?: string
}

/** 主页列表用的小号平面料盘，与设备管理页 AMS 料盘图形保持同一视觉语言 */
export default function MiniSpool({ color, percent, ringColor, className }: MiniSpoolProps) {
    const maskId = useId()
    const hex = normalizeColor(color)
    const luminance = getLuminance(hex)
    const light = luminance != null && luminance > 200
    const progress = percent == null ? null : Math.min(100, Math.max(0, percent))

    return (
        <span className={cn('inline-block shrink-0', className)} data-keep-round>
            <svg viewBox="0 0 100 100" className="block h-full w-full" aria-hidden="true">
                <defs>
                    <mask id={maskId}>
                        <rect width="100" height="100" fill="#fff" />
                        <circle cx="50" cy="50" r="13" fill="#000" />
                    </mask>
                </defs>

                {progress != null && (
                    <>
                        <circle cx="50" cy="50" r={RING_RADIUS} fill="none" strokeWidth="7" className="stroke-foreground/10" />
                        {progress > 0 && (
                            <circle
                                cx="50" cy="50" r={RING_RADIUS}
                                fill="none"
                                stroke={ringColor || hex || 'currentColor'}
                                strokeWidth="7"
                                strokeLinecap="round"
                                strokeDasharray={`${(RING_CIRCUMFERENCE * Math.max(progress, 3)) / 100} ${RING_CIRCUMFERENCE}`}
                                transform="rotate(-90 50 50)"
                            />
                        )}
                    </>
                )}

                <g mask={`url(#${maskId})`}>
                    {hex ? (
                        <>
                            <circle cx="50" cy="50" r={progress != null ? 34 : 46} fill={hex} />
                            {(progress != null ? [28, 22] : [38, 30, 22]).map((r) => (
                                <circle
                                    key={r}
                                    cx="50" cy="50" r={r}
                                    fill="none"
                                    stroke={light ? '#000' : '#fff'}
                                    strokeOpacity={light ? 0.1 : 0.18}
                                    strokeWidth="1"
                                />
                            ))}
                            <circle cx="50" cy="50" r="18" fill="#000" fillOpacity={light ? 0.08 : 0.2} />
                            <circle
                                cx="50" cy="50" r={progress != null ? 34 : 46}
                                fill="none"
                                strokeWidth="1.5"
                                className="stroke-foreground/15"
                            />
                        </>
                    ) : (
                        <circle
                            cx="50" cy="50" r={progress != null ? 34 : 46}
                            strokeWidth="1.5"
                            strokeDasharray="4 4"
                            className="fill-foreground/[0.05] stroke-foreground/25"
                        />
                    )}
                </g>
                <circle cx="50" cy="50" r="13" fill="none" strokeWidth="1.5" className="stroke-foreground/15" />
            </svg>
        </span>
    )
}
