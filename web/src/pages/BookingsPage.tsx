import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { bookingsApi, type PoolTable, type Customer, type Session } from '@/lib/api'
import { formatRp, formatDuration } from '@/lib/utils'
import { useSessionTimer } from '@/hooks/useSessionTimer'
import { Clock, Users, Play, X, Check } from 'lucide-react'

export default function BookingsPage() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [startModal, setStartModal] = useState<PoolTable | null>(null)

  const { data, isLoading } = useQuery({
    queryKey: ['bookings'],
    queryFn: bookingsApi.page,
    refetchInterval: 30_000,
  })

  const start = useMutation({
    mutationFn: ({ tableId, customerId, priceTier }: { tableId: number; customerId: number; priceTier: number }) =>
      bookingsApi.start({ table_id: tableId, customer_id: customerId, billing_type: 'open', duration_minutes: 0, price_tier: priceTier }),
    onSuccess: (res: { session_id: number }) => {
      qc.invalidateQueries({ queryKey: ['bookings'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      navigate(`/bookings/${res.session_id}`)
    },
  })

  if (isLoading) return <PageSkeleton />

  const { tables, customers, active_sessions, price_labels } = data!
  const sessionByTable = new Map(active_sessions.map((s) => [s.table_id, s]))

  return (
    <div className="p-6 space-y-6">
      <div>
        <h1 className="text-xl font-semibold text-white">Bookings</h1>
        <p className="text-sm text-gray-500">Select a table to start a new session</p>
      </div>

      {/* Table grid */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
        {tables.map((table) => {
          const session = sessionByTable.get(table.id)
          return (
            <TableCard
              key={table.id}
              table={table}
              session={session}
              onClick={() => {
                if (!session) setStartModal(table)
                else navigate(`/bookings/${session.id}`)
              }}
            />
          )
        })}
      </div>

      {/* Active sessions list */}
      {active_sessions.length > 0 && (
        <div>
          <h2 className="text-sm font-medium text-gray-400 mb-3">Active Sessions</h2>
          <div className="space-y-2">
            {active_sessions.map((s) => (
              <ActiveSessionRow
                key={s.id}
                session={s}
                onClick={() => navigate(`/bookings/${s.id}`)}
              />
            ))}
          </div>
        </div>
      )}

      {/* Start modal */}
      {startModal && (
        <StartBookingModal
          table={startModal}
          customers={customers}
          priceLabels={price_labels}
          isPending={start.isPending}
          error={start.error?.message}
          onStart={(customerId, priceTier) => start.mutate({ tableId: startModal.id, customerId, priceTier })}
          onClose={() => setStartModal(null)}
        />
      )}
    </div>
  )
}

function TableCard({
  table, session, onClick,
}: { table: PoolTable; session?: Session; onClick: () => void }) {
  const { charge } = useSessionTimer(session?.started_at ?? '', session?.hourly_rate ?? table.hourly_rate, !!session)
  const occupied = table.status === 'occupied'

  return (
    <button
      onClick={onClick}
      className={`card p-4 text-left transition-all hover:border-gray-600 active:scale-95 ${
        occupied ? 'border-yellow-700/50 bg-yellow-950/20' : 'hover:bg-gray-800/50'
      }`}
    >
      <div className="flex items-start justify-between mb-3">
        <span className="text-xs font-medium text-gray-500 uppercase tracking-wide">Table</span>
        <span className={occupied ? 'badge-yellow' : 'badge-green'}>
          {occupied ? 'Occupied' : 'Free'}
        </span>
      </div>
      <p className="text-lg font-bold text-white mb-1">{table.name}</p>
      <p className="text-xs text-gray-500">{formatRp(session?.hourly_rate ?? table.hourly_rate)}/hr</p>
      {session && (
        <div className="mt-3 pt-3 border-t border-gray-800">
          <p className="text-xs text-gray-400 truncate">{session.customer_name}</p>
          <p className="text-sm font-semibold text-yellow-400 mt-1">{formatRp(charge)}</p>
          <p className="text-xs text-gray-500">
            {formatDuration(session.started_at)}
            {session.rate_label ? ` · ${session.rate_label}` : ''}
          </p>
        </div>
      )}
    </button>
  )
}

function ActiveSessionRow({ session, onClick }: { session: Session; onClick: () => void }) {
  const { charge } = useSessionTimer(session.started_at, session.hourly_rate, true)

  return (
    <button
      onClick={onClick}
      className="card w-full flex items-center gap-4 p-4 hover:bg-gray-800/50 transition-colors text-left"
    >
      <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-yellow-900/30">
        <Clock className="h-5 w-5 text-yellow-400" />
      </div>
      <div className="flex-1 min-w-0">
        <p className="text-sm font-medium text-white">{session.table_name}</p>
        <p className="text-xs text-gray-400 flex items-center gap-1">
          <Users className="h-3 w-3" />
          {session.customer_name} · {formatDuration(session.started_at)}
        </p>
      </div>
      <div className="text-right">
        <p className="text-sm font-semibold text-yellow-400">{formatRp(charge)}</p>
        <p className="text-xs text-gray-500">table charge</p>
      </div>
    </button>
  )
}

function StartBookingModal({
  table, customers, priceLabels, isPending, error, onStart, onClose,
}: {
  table: PoolTable
  customers: Customer[]
  priceLabels: string[]
  isPending: boolean
  error?: string
  onStart: (customerId: number, priceTier: number) => void
  onClose: () => void
}) {
  const [customerId, setCustomerId] = useState('')

  const tiers = [table.price1, table.price2, table.price3]
    .map((price, i) => ({ tier: i + 1, label: priceLabels[i] ?? `Price ${i + 1}`, price }))
    .filter((t) => t.price > 0)
  const [tier, setTier] = useState(tiers[0]?.tier ?? 1)

  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm sm:p-4">
      <div className="card w-full sm:max-w-sm p-5 sm:p-6 space-y-4 max-h-[90vh] overflow-y-auto rounded-2xl rounded-b-none sm:rounded-b-2xl">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-semibold text-white">Start Booking</h2>
            <p className="text-sm text-gray-500">{table.name}</p>
          </div>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div>
          <label className="label">Select Customer</label>
          <select
            className="input"
            value={customerId}
            onChange={(e) => setCustomerId(e.target.value)}
          >
            <option value="">— Choose customer —</option>
            {customers.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name} {c.phone ? `(${c.phone})` : ''}
              </option>
            ))}
          </select>
        </div>

        <div>
          <label className="label">Price</label>
          <div className="space-y-2">
            {tiers.map((t) => {
              const selected = t.tier === tier
              return (
                <button
                  key={t.tier}
                  type="button"
                  onClick={() => setTier(t.tier)}
                  className={`flex w-full items-center justify-between rounded-lg border px-3 py-2.5 text-left transition-colors ${
                    selected
                      ? 'border-brand-500 bg-brand-600/20'
                      : 'border-gray-700 bg-gray-800 hover:border-gray-600'
                  }`}
                >
                  <span className="flex items-center gap-2">
                    <span className={`flex h-4 w-4 items-center justify-center rounded-full border ${selected ? 'border-brand-400 bg-brand-500' : 'border-gray-600'}`}>
                      {selected && <Check className="h-3 w-3 text-white" />}
                    </span>
                    <span className={`text-sm ${selected ? 'font-medium text-brand-300' : 'text-gray-300'}`}>{t.label}</span>
                  </span>
                  <span className="text-sm font-semibold text-white">
                    {formatRp(t.price)}<span className="text-xs font-normal text-gray-500">/hr</span>
                  </span>
                </button>
              )
            })}
          </div>
        </div>

        {error && <p className="text-sm text-red-400">{error}</p>}

        <div className="flex gap-2">
          <button className="btn-secondary flex-1" onClick={onClose} disabled={isPending}>
            Cancel
          </button>
          <button
            className="btn-primary flex-1"
            disabled={!customerId || isPending}
            onClick={() => onStart(Number(customerId), tier)}
          >
            <Play className="h-4 w-4" />
            {isPending ? 'Starting…' : 'Start'}
          </button>
        </div>
      </div>
    </div>
  )
}

function PageSkeleton() {
  return (
    <div className="p-6 space-y-6 animate-pulse">
      <div className="h-7 w-32 bg-gray-800 rounded" />
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
        {Array.from({ length: 6 }).map((_, i) => (
          <div key={i} className="card h-36" />
        ))}
      </div>
    </div>
  )
}
