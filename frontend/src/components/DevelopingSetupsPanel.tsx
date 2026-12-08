import { ArrowDownRight, ArrowUpRight, Clock } from 'lucide-react'

import { cn } from '@/lib/cn'
import { fmtDateTime, fmtSigned } from '@/lib/format'
import type { Setup, SetupState } from '@/lib/types'
import { Badge, Card, CardBody, CardHeader, EmptyState } from '@/components/ui'

// The setup sequence, in strategy order. Each entry names the state the setup is
// in once that step is satisfied.
const steps: Array<{ key: SetupState; label: string; done: SetupState[] }> = [
  { key: 'WAITING_FOR_EXTREME', label: 'Extreme', done: ['EXTREME_REACHED'] },
  {
    key: 'WAITING_FOR_COLOR_REVERSAL',
    label: 'Reversal',
    done: ['COLOR_REVERSAL_CONFIRMED'],
  },
  {
    key: 'WAITING_FOR_EMA_CONFIRMATION',
    label: 'Entry',
    done: ['ENTRY_CONFIRMED'],
  },
]

const stateLabels: Record<SetupState, string> = {
  WAITING_FOR_EXTREME: 'waiting for the extreme',
  EXTREME_REACHED: 'extreme reached',
  WAITING_FOR_COLOR_REVERSAL: 'waiting for the colour reversal',
  COLOR_REVERSAL_CONFIRMED: 'colour reversed',
  WAITING_FOR_EMA_CONFIRMATION: 'waiting for the CT volume / EMA confirmation',
  ENTRY_CONFIRMED: 'entry confirmed',
  INVALIDATED: 'invalidated',
  EXPIRED: 'expired',
}

function completedCount(state: SetupState): number {
  if (state === 'WAITING_FOR_EXTREME') return 0
  if (state === 'EXTREME_REACHED' || state === 'WAITING_FOR_COLOR_REVERSAL') return 1
  if (state === 'COLOR_REVERSAL_CONFIRMED' || state === 'WAITING_FOR_EMA_CONFIRMATION') return 2
  if (state === 'ENTRY_CONFIRMED') return 3
  return 0
}

function directionTone(direction: Setup['direction']): 'bull' | 'bear' {
  return direction === 'LONG' ? 'bull' : 'bear'
}

function SetupRow({ setup }: { setup: Setup }) {
  const done = completedCount(setup.state)
  const tone = directionTone(setup.direction)
  const Icon = setup.direction === 'LONG' ? ArrowUpRight : ArrowDownRight

  return (
    <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span
          className={cn(
            'flex h-6 w-6 items-center justify-center rounded-full',
            tone === 'bull' ? 'bg-bull/15 text-bull' : 'bg-bear/15 text-bear',
          )}
        >
          <Icon className="h-3.5 w-3.5" />
        </span>
        <span className="text-sm font-semibold text-slate-200">{setup.direction}</span>
        <Badge tone={tone} dot>
          {stateLabels[setup.state]}
        </Badge>
        <span className="ml-auto flex items-center gap-1 text-[11px] text-slate-500">
          <Clock className="h-3 w-3" />
          {fmtDateTime(setup.updatedAt)}
        </span>
      </div>

      <div className="mt-3 flex items-center gap-1.5">
        {steps.map((step, index) => {
          const stepDone = done > index
          const stepActive = done === index
          return (
            <div key={step.key} className="flex flex-1 items-center gap-1.5">
              <div
                className={cn(
                  'h-1.5 flex-1 rounded-full transition',
                  stepDone && 'bg-accent-500/70',
                  !stepDone && stepActive && 'animate-pulseSoft bg-accent-500/35',
                  !stepDone && !stepActive && 'bg-white/[0.08]',
                )}
                title={step.label}
              />
            </div>
          )
        })}
      </div>

      <div className="mt-3 grid grid-cols-2 gap-2 text-[11px] sm:grid-cols-3">
        <div>
          <p className="text-slate-500">Extreme</p>
          <p className="font-mono text-slate-300">
            {setup.extremeValue === undefined ? '—' : fmtSigned(setup.extremeValue)}
          </p>
          <p className="text-slate-500">{setup.extremeTime ? fmtDateTime(setup.extremeTime) : 'not reached'}</p>
        </div>
        <div>
          <p className="text-slate-500">Reversal</p>
          <p className="font-mono text-slate-300">{setup.reversalColor ?? '—'}</p>
          <p className="text-slate-500">{setup.reversalTime ? fmtDateTime(setup.reversalTime) : 'not latched'}</p>
        </div>
        <div>
          <p className="text-slate-500">EMA confirmation</p>
          <p className="font-mono text-slate-300">
            {setup.emaPrice === undefined ? '—' : fmtSigned(setup.emaPrice)}
          </p>
          <p className="text-slate-500">{setup.emaTime ? fmtDateTime(setup.emaTime) : 'not confirmed'}</p>
        </div>
      </div>

      <p className="mt-2 text-[11px] text-slate-500">
        entry {setup.entrySensitivity} · exit {setup.exitSensitivity}
        {setup.signalId ? ` · signal ${setup.signalId.slice(0, 8)}` : ''}
        {setup.invalidationReason ? ` · ${setup.invalidationReason}` : ''}
      </p>
    </div>
  )
}

/**
 * DevelopingSetupsPanel shows the detections in progress on the selected stream.
 *
 * They are deliberately separate from the active trade: detection and trade
 * management are independent, so a setup can form while a position is open. An
 * empty list therefore does not mean the engine is idle.
 */
export function DevelopingSetupsPanel({ setups }: { setups: Setup[] }) {
  return (
    <Card>
      <CardHeader
        title="Developing setups"
        subtitle="Detected independently of the active trade"
        action={<Badge tone={setups.length > 0 ? 'accent' : 'neutral'}>{setups.length}</Badge>}
      />
      <CardBody className="space-y-2">
        {setups.length === 0 ? (
          <EmptyState
            title="No setup in progress"
            description="No direction is between an extreme and its entry confirmation on this stream right now."
          />
        ) : (
          setups.map((setup) => <SetupRow key={setup.id} setup={setup} />)
        )}
      </CardBody>
    </Card>
  )
}
