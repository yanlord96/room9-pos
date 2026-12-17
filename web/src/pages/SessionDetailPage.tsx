import { useState } from 'react'
import { useParams, useNavigate } from 'react-router-dom'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { bookingsApi, ordersApi, tablesApi, type MenuItem, type Order } from '@/lib/api'
import { formatRp, formatDateTime } from '@/lib/utils'
import { useSessionTimer } from '@/hooks/useSessionTimer'
import {
  ArrowLeft, Square, Plus, Minus, Trash2, ShoppingCart,
  Clock, User, Table2, X, Banknote, QrCode, Building2, UtensilsCrossed, TimerReset, ArrowRightLeft,
} from 'lucide-react'

export default function SessionDetailPage() {
  const { id } = useParams<{ id: string }>()
  const sessionId = Number(id)
  const navigate = useNavigate()
  const qc = useQueryClient()

  const { data, isLoading } = useQuery({
    queryKey: ['session', sessionId],
    queryFn: () => bookingsApi.detail(sessionId),
  })

  const [paymentModal, setPaymentModal] = useState(false)
  const [extendModal, setExtendModal] = useState(false)
  const [transferModal, setTransferModal] = useState(false)

  const extendSession = useMutation({
    mutationFn: (addMinutes: number) => bookingsApi.extend(sessionId, addMinutes),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['session', sessionId] }),
  })

  const transfer = useMutation({
    mutationFn: (tableId: number) => bookingsApi.transfer(sessionId, tableId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['session', sessionId] })
      qc.invalidateQueries({ queryKey: ['bookings'] })
      qc.invalidateQueries({ queryKey: ['tables'] })
    },
  })

  const endSession = useMutation({
    mutationFn: (paymentMethod: string) => bookingsApi.end(sessionId, paymentMethod),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['bookings'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      qc.invalidateQueries({ queryKey: ['payments'] })
      qc.invalidateQueries({ queryKey: ['tables'] })
      navigate(`/bookings/${sessionId}/receipt`)
    },
  })

  const invalidateAfterStockChange = () => {
    qc.invalidateQueries({ queryKey: ['session', sessionId] })
    qc.invalidateQueries({ queryKey: ['menu'] })
    qc.invalidateQueries({ queryKey: ['bookings'] })
    qc.invalidateQueries({ queryKey: ['dashboard'] })
  }

  const addOrder = useMutation({
    mutationFn: (vars: { menu_item_id: number; quantity: number; note?: string }) =>
      ordersApi.create({ session_id: sessionId, ...vars }),
    onSuccess: invalidateAfterStockChange,
  })

  const deleteOrder = useMutation({
    mutationFn: (orderId: number) => ordersApi.delete(orderId),
    onSuccess: invalidateAfterStockChange,
  })

  const { charge: tableCharge, timerDisplay, isExpired } = useSessionTimer(
    data?.session.started_at ?? '',
    data?.session.hourly_rate ?? 0,
    data?.session.status === 'active',
    data?.session.billing_type,
    data?.session.duration_minutes,
  )

  if (isLoading) return <DetailSkeleton />

  const { session, orders, menu_items } = data!
  const fnbTotal = orders.reduce((sum, o) => sum + o.quantity * o.unit_price, 0)
  const grandTotal = tableCharge + fnbTotal

  const byCategory = menu_items.reduce<Record<string, MenuItem[]>>((acc, item) => {
    if (!acc[item.category]) acc[item.category] = []
    acc[item.category].push(item)
    return acc
  }, {})

  return (
    <div className="flex h-full flex-col">
      {/* Header */}
      <div className="flex items-center gap-4 border-b border-gray-800 px-6 py-4">
        <button onClick={() => navigate('/bookings')} className="btn-ghost p-2 rounded-lg">
          <ArrowLeft className="h-4 w-4" />
        </button>
        <div className="flex-1">
          <h1 className="text-base font-semibold text-white flex items-center gap-2">
            <Table2 className="h-4 w-4 text-gray-400" />
            {session.table_name}
            <span className="badge-yellow ml-1">Active</span>
          </h1>
          <p className="text-xs text-gray-500 flex items-center gap-3 mt-0.5">
            <span className="flex items-center gap-1"><User className="h-3 w-3" />{session.customer_name}</span>
            <span className="flex items-center gap-1"><Clock className="h-3 w-3" />{formatDateTime(session.started_at)}</span>
            <span className={`font-mono font-semibold ${isExpired ? 'text-red-400' : 'text-brand-400'}`}>
              {session.billing_type === 'fixed'
                ? (isExpired ? '⚠ Time up' : `${timerDisplay} left`)
                : timerDisplay}
            </span>
          </p>
        </div>
        <button
          onClick={() => setTransferModal(true)}
          className="btn-secondary"
        >
          <ArrowRightLeft className="h-4 w-4" />
          Pindah Meja
        </button>
        {session.billing_type === 'fixed' && (
          <button
            onClick={() => setExtendModal(true)}
            className="btn-secondary"
          >
            <TimerReset className="h-4 w-4" />
            Extend
          </button>
        )}
        <button
          onClick={() => setPaymentModal(true)}
          disabled={endSession.isPending}
          className="btn-danger"
        >
          <Square className="h-4 w-4" />
          {endSession.isPending ? 'Ending…' : 'End Session'}
        </button>
      </div>

      <div className="flex flex-1 overflow-hidden">
        {/* Left: order list + totals */}
        <div className="flex w-80 shrink-0 flex-col border-r border-gray-800">
          {/* Charges — visible to staff too, so they can quote the bill and take payment */}
          <div className="p-4 space-y-3 border-b border-gray-800">
            <ChargeRow label="Table Charge" value={tableCharge} highlight />
            <ChargeRow label="Pesanan (F&B & Retail)" value={fnbTotal} />
            <div className="border-t border-gray-700 pt-3">
              <ChargeRow label="Grand Total" value={grandTotal} bold />
            </div>
          </div>

          {/* Orders */}
          <div className="flex-1 overflow-y-auto p-4">
            <div className="flex items-center justify-between mb-3">
              <p className="text-xs font-medium text-gray-500 uppercase tracking-wide">Orders</p>
              {orders.length > 0 && (
                <button
                  onClick={() => navigate(`/bookings/${sessionId}/kitchen`)}
                  className="btn-ghost btn-sm text-xs flex items-center gap-1 text-orange-400 hover:text-orange-300"
                >
                  <UtensilsCrossed className="h-3 w-3" />
                  Print Dapur
                </button>
              )}
            </div>
            {orders.length === 0 ? (
              <p className="text-sm text-gray-600 text-center mt-8">No orders yet</p>
            ) : (
              <div className="space-y-2">
                {orders.map((o) => (
                  <OrderItem
                    key={o.id}
                    order={o}
                    onDelete={() => deleteOrder.mutate(o.id)}
                  />
                ))}
              </div>
            )}
          </div>
        </div>

        {extendModal && (
          <ExtendModal
            isPending={extendSession.isPending}
            onConfirm={(mins) => extendSession.mutate(mins, { onSuccess: () => setExtendModal(false) })}
            onClose={() => setExtendModal(false)}
          />
        )}

        {transferModal && (
          <TransferModal
            currentTableId={session.table_id}
            isPending={transfer.isPending}
            error={transfer.error?.message}
            onConfirm={(tableId) => transfer.mutate(tableId, { onSuccess: () => setTransferModal(false) })}
            onClose={() => setTransferModal(false)}
          />
        )}

        {paymentModal && (
        <PaymentModal
          total={grandTotal}
          isPending={endSession.isPending}
          showTotal={true}
          onConfirm={(method) => endSession.mutate(method)}
          onClose={() => setPaymentModal(false)}
        />
      )}

      {/* Right: menu */}
        <div className="flex-1 overflow-y-auto p-4">
          <p className="text-xs font-medium text-gray-500 uppercase tracking-wide mb-4">Menu</p>
          {Object.entries(byCategory).map(([category, items]) => (
            <div key={category} className="mb-6">
              <p className="text-xs font-semibold text-gray-400 uppercase tracking-wide mb-2">{category}</p>
              <div className="grid grid-cols-2 gap-2 xl:grid-cols-3">
                {items.map((item) => (
                  <MenuItemCard
                    key={item.id}
                    item={item}
                    onAdd={(qty, note) => addOrder.mutate({ menu_item_id: item.id, quantity: qty, note })}
                    isPending={addOrder.isPending}
                  />
                ))}
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

function ChargeRow({
  label, value, highlight, bold,
}: { label: string; value: number; highlight?: boolean; bold?: boolean }) {
  return (
    <div className="flex items-center justify-between">
      <span className={`text-sm ${bold ? 'font-semibold text-white' : 'text-gray-400'}`}>{label}</span>
      <span className={`text-sm font-semibold ${highlight ? 'text-yellow-400' : bold ? 'text-white' : 'text-gray-200'}`}>
        {formatRp(value)}
      </span>
    </div>
  )
}

function OrderItem({ order, onDelete }: { order: Order; onDelete: () => void }) {
  return (
    <div className="flex items-start gap-3 rounded-lg bg-gray-800 px-3 py-2">
      <div className="flex-1 min-w-0">
        <p className="text-xs font-medium text-gray-200 truncate">{order.item_name}</p>
        <p className="text-xs text-gray-500">{order.quantity} × {formatRp(order.unit_price)}</p>
        {order.note && (
          <p className="text-xs text-yellow-400 mt-0.5 truncate">"{order.note}"</p>
        )}
      </div>
      <span className="text-xs font-semibold text-gray-300 mt-0.5">
        {formatRp(order.quantity * order.unit_price)}
      </span>
      <button onClick={onDelete} className="text-gray-600 hover:text-red-400 transition-colors mt-0.5">
        <Trash2 className="h-3.5 w-3.5" />
      </button>
    </div>
  )
}

function MenuItemCard({
  item, onAdd, isPending,
}: { item: MenuItem; onAdd: (qty: number, note: string) => void; isPending: boolean }) {
  const [qty, setQty] = useState(1)
  const [note, setNote] = useState('')
  const outOfStock = item.stock !== -1 && item.stock === 0
  const lowStock = item.stock !== -1 && item.stock > 0 && item.stock <= 5

  return (
    <div className={`card p-3 space-y-2 ${outOfStock ? 'opacity-50' : ''}`}>
      <div>
        <p className="text-sm font-medium text-white leading-tight">
          {item.name}
          {item.is_combo && <span className="ml-1.5 text-[10px] font-semibold px-1 py-0.5 rounded bg-brand-600/20 text-brand-400 align-middle">Combo</span>}
        </p>
        <div className="flex items-center justify-between">
          <p className="text-xs text-brand-400 font-semibold">{formatRp(item.price)}</p>
          {item.stock !== -1 && (
            <span className={`text-xs font-medium ${outOfStock ? 'text-red-400' : lowStock ? 'text-yellow-400' : 'text-gray-500'}`}>
              {outOfStock ? 'Habis' : `Stok: ${item.stock}`}
            </span>
          )}
        </div>
      </div>
      <input
        type="text"
        placeholder="Catatan dapur..."
        value={note}
        onChange={(e) => setNote(e.target.value)}
        disabled={outOfStock}
        className="input text-xs py-1 px-2 w-full disabled:opacity-30"
      />
      <div className="flex items-center gap-2">
        <div className="flex items-center gap-1 rounded-lg bg-gray-800 p-0.5">
          <button
            onClick={() => setQty(Math.max(1, qty - 1))}
            disabled={outOfStock}
            className="p-1 text-gray-400 hover:text-white disabled:opacity-30"
          >
            <Minus className="h-3 w-3" />
          </button>
          <span className="w-6 text-center text-xs font-medium text-white">{qty}</span>
          <button
            onClick={() => setQty(Math.min(item.stock === -1 ? 99 : item.stock, qty + 1))}
            disabled={outOfStock}
            className="p-1 text-gray-400 hover:text-white disabled:opacity-30"
          >
            <Plus className="h-3 w-3" />
          </button>
        </div>
        <button
          onClick={() => { onAdd(qty, note); setQty(1); setNote('') }}
          disabled={isPending || outOfStock}
          className="btn-primary btn-sm flex-1"
        >
          <ShoppingCart className="h-3 w-3" />
          {outOfStock ? 'Habis' : 'Add'}
        </button>
      </div>
    </div>
  )
}

function TransferModal({ currentTableId, isPending, error, onConfirm, onClose }: {
  currentTableId: number
  isPending: boolean
  error?: string
  onConfirm: (tableId: number) => void
  onClose: () => void
}) {
  const { data, isLoading } = useQuery({ queryKey: ['tables'], queryFn: tablesApi.list })
  const available = (data?.tables ?? []).filter((t) => t.status === 'available' && t.id !== currentTableId)

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4">
      <div className="card w-full max-w-sm p-6 space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-semibold text-white">Pindah Meja</h2>
            <p className="text-xs text-gray-500 mt-0.5">Pilih meja kosong tujuan. Bill tetap berjalan.</p>
          </div>
          <button onClick={onClose} className="btn-ghost p-1.5"><X className="h-4 w-4" /></button>
        </div>

        {isLoading ? (
          <p className="text-sm text-gray-500 text-center py-4">Memuat meja…</p>
        ) : available.length === 0 ? (
          <p className="text-sm text-gray-500 text-center py-4">Tidak ada meja kosong</p>
        ) : (
          <div className="grid grid-cols-2 gap-2 max-h-64 overflow-y-auto">
            {available.map((t) => (
              <button
                key={t.id}
                onClick={() => onConfirm(t.id)}
                disabled={isPending}
                className="btn-secondary py-3 flex flex-col items-center gap-0.5 disabled:opacity-50"
              >
                <span className="text-sm font-semibold text-white">{t.name}</span>
                <span className="text-xs text-gray-500">{formatRp(t.hourly_rate)}/jam</span>
              </button>
            ))}
          </div>
        )}

        {error && <p className="text-xs text-red-400">{error}</p>}
      </div>
    </div>
  )
}

function ExtendModal({ isPending, onConfirm, onClose }: {
  isPending: boolean
  onConfirm: (minutes: number) => void
  onClose: () => void
}) {
  const [custom, setCustom] = useState('')
  const presets = [30, 60, 90, 120]

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4">
      <div className="card w-full max-w-sm p-6 space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold text-white">Extend Session</h2>
          <button onClick={onClose} className="btn-ghost p-1.5"><X className="h-4 w-4" /></button>
        </div>

        <div className="grid grid-cols-2 gap-2">
          {presets.map((m) => (
            <button
              key={m}
              onClick={() => onConfirm(m)}
              disabled={isPending}
              className="btn-secondary py-3 text-sm font-semibold"
            >
              +{m < 60 ? `${m} menit` : `${m / 60} jam`}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-2">
          <input
            type="number"
            min={1}
            placeholder="Menit custom..."
            value={custom}
            onChange={(e) => setCustom(e.target.value)}
            className="input flex-1 text-sm"
          />
          <button
            onClick={() => { const m = parseInt(custom); if (m > 0) onConfirm(m) }}
            disabled={isPending || !custom || parseInt(custom) <= 0}
            className="btn-primary btn-sm px-4"
          >
            Tambah
          </button>
        </div>
      </div>
    </div>
  )
}

function PaymentModal({ total, isPending, showTotal, onConfirm, onClose }: {
  total: number
  isPending: boolean
  showTotal?: boolean
  onConfirm: (method: string) => void
  onClose: () => void
}) {
  const [method, setMethod] = useState('cash')

  const methods = [
    { value: 'cash', label: 'Cash', icon: Banknote, color: 'text-green-400', bg: 'bg-green-900/20', border: 'border-green-700' },
    { value: 'qris', label: 'QRIS', icon: QrCode, color: 'text-purple-400', bg: 'bg-purple-900/20', border: 'border-purple-700' },
    { value: 'transfer', label: 'Transfer', icon: Building2, color: 'text-blue-400', bg: 'bg-blue-900/20', border: 'border-blue-700' },
  ]

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4">
      <div className="card w-full max-w-sm p-6 space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold text-white">Select Payment Method</h2>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>

        {showTotal && (
          <div className="text-center py-2">
            <p className="text-xs text-gray-500 mb-1">Total Amount</p>
            <p className="text-2xl font-bold text-white">{formatRp(total)}</p>
          </div>
        )}

        <div className="grid grid-cols-3 gap-2">
          {methods.map(({ value, label, icon: Icon, color, bg, border }) => (
            <button
              key={value}
              onClick={() => setMethod(value)}
              className={`flex flex-col items-center gap-2 rounded-xl border p-4 transition-colors ${
                method === value ? `${bg} ${border} ${color}` : 'border-gray-700 bg-gray-800 text-gray-400 hover:border-gray-600'
              }`}
            >
              <Icon className="h-6 w-6" />
              <span className="text-xs font-medium">{label}</span>
            </button>
          ))}
        </div>

        <div className="flex gap-2">
          <button className="btn-secondary flex-1" onClick={onClose} disabled={isPending}>Cancel</button>
          <button className="btn-primary flex-1" disabled={isPending} onClick={() => onConfirm(method)}>
            <Square className="h-4 w-4" />
            {isPending ? 'Processing…' : 'Confirm & End'}
          </button>
        </div>
      </div>
    </div>
  )
}

function DetailSkeleton() {
  return (
    <div className="p-6 space-y-4 animate-pulse">
      <div className="h-8 w-48 bg-gray-800 rounded" />
      <div className="flex gap-4">
        <div className="w-80 h-96 bg-gray-800 rounded-xl" />
        <div className="flex-1 h-96 bg-gray-800 rounded-xl" />
      </div>
    </div>
  )
}
