import { Check, X } from 'lucide-react'
import { cn } from '@/lib/cn'
import type { SignalState, SignalStatus } from '@/lib/types'

const steps: Array<{ label: string; states: SignalState[] }> = [
  { label: 'Extreme', states: ['EXTREME_DETECTED'] },
  { label: 'Reversal', states: ['REVERSAL_DETECTED', 'WAITING_ENTRY_CONFIRMATION'] },
  { label: 'Entry', states: ['ENTRY_CONFIRMED', 'WAITING_EXIT_EXTREME'] },
  { label: 'Exit reversal', states: ['EXIT_REVERSAL_DETECTED'] },
  { label: 'Completed', states: ['COMPLETED'] },
]

function activeIndex(state: SignalState): number {
  return steps.findIndex((step) => step.states.includes(state))
}

export function StateMachine({ state, status }: { state: SignalState; status?: SignalStatus }) {
  if (state === 'INVALIDATED' || status === 'INVALIDATED') {
    return (
      <div className="flex items-start gap-3 rounded-xl border border-bear/25 bg-bear/[0.07] p-4">
        <span className="mt-0.5 rounded-full bg-bear/15 p-1 text-bear">
          <X className="h-3.5 w-3.5" />
        </span>
        <div>
          <p className="text-sm font-semibold text-bear">Setup invalidated</p>
          <p className="mt-0.5 text-xs text-slate-400">
            The oscillator reached the opposite extreme before entry confirmation. The setup is kept in history for
            review.
          </p>
        </div>
      </div>
    )
  }

  if (state === 'IDLE') {
    return (
      <div className="flex items-center gap-3 rounded-xl border border-white/[0.07] bg-white/[0.02] p-4">
        <span className="h-2 w-2 animate-pulseSoft rounded-full bg-slate-500" />
        <div>
          <p className="text-sm font-medium text-slate-300">Waiting for a new extreme</p>
          <p className="mt-0.5 text-xs text-slate-500">The engine is idle and scanning closed candles.</p>
        </div>
      </div>
    )
  }

  const current = activeIndex(state)
  return (
    <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3 sm:p-4">
      <div className="flex min-w-[360px] items-center overflow-x-auto sm:min-w-0">
        {steps.map((step, index) => {
          const done = current > index
          const active = current === index
          return (
            <div key={step.label} className={index === steps.length - 1 ? 'flex items-center' : 'flex flex-1 items-center'}>
              <div className="flex flex-col items-center gap-1.5">
                <div
                  className={cn(
                    'flex h-6 w-6 items-center justify-center rounded-full border text-[10px] font-bold transition',
                    done && 'border-accent-500/60 bg-accent-500/20 text-accent-400',
                    active && 'animate-pulseSoft border-accent-400 bg-accent-500 text-base-950',
                    !done && !active && 'border-white/10 bg-white/[0.03] text-slate-600',
                  )}
                >
                  {done ? <Check className="h-3.5 w-3.5" /> : index + 1}
                </div>
                <span
                  className={cn(
                    'whitespace-nowrap text-[9px] font-semibold uppercase tracking-wide sm:text-[10px]',
                    active ? 'text-accent-400' : done ? 'text-slate-400' : 'text-slate-600',
                  )}
                >
                  {step.label}
                </span>
              </div>
              {index < steps.length - 1 && (
                <div
                  className={cn(
                    'mx-1.5 mb-4 h-px flex-1',
                    current > index ? 'bg-accent-500/50' : 'bg-white/[0.07]',
                  )}
                />
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
}
