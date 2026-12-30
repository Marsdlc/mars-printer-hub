import type { ComponentProps } from 'react'
import { Check, Loader2, RefreshCw, type LucideIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useActionFeedback, type FeedbackPhase } from '@/hooks/useActionFeedback'

type ButtonProps = Omit<ComponentProps<typeof Button>, 'onClick'>

interface PhaseButtonProps extends ButtonProps {
    icon: LucideIcon
    phase: FeedbackPhase
    onClick: () => void
}

/** 图标随操作阶段变化的按钮：执行时转动，成功后短暂显示对勾 */
export function PhaseButton({ icon: Icon, phase, children, ...props }: PhaseButtonProps) {
    const BusyIcon = Icon === RefreshCw ? RefreshCw : Loader2

    return (
        // 执行时不使用 disabled，否则按钮变淡，转动更不明显
        <Button type="button" {...props} aria-busy={phase === 'busy'}>
            {phase === 'busy' && <BusyIcon className="animate-spin" />}
            {phase === 'done' && (
                <Check className="animate-in zoom-in-50 in-data-[variant=outline]:text-emerald-600 dark:in-data-[variant=outline]:text-emerald-400" />
            )}
            {phase === 'idle' && <Icon />}
            {children}
            <span role="status" className="sr-only">
                {phase === 'busy' ? '正在处理' : phase === 'done' ? '已完成' : ''}
            </span>
        </Button>
    )
}

interface FeedbackButtonProps extends ButtonProps {
    icon: LucideIcon
    /** 返回是否成功，失败原因由调用方提示 */
    onAction: () => Promise<boolean>
}

/** 自行管理阶段的 PhaseButton，适合只由这一个按钮触发的操作 */
export default function FeedbackButton({ onAction, ...props }: FeedbackButtonProps) {
    const { run, phaseOf, busy } = useActionFeedback<'action'>()

    return (
        <PhaseButton
            {...props}
            phase={phaseOf('action')}
            onClick={() => {
                if (!busy) void run('action', onAction)
            }}
        />
    )
}
