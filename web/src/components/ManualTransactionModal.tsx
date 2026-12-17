import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { bookingsApi, menuApi, paymentsApi, type ManualSessionInput } from '@/lib/api'
import { formatRp, groupMenuItems } from '@/lib/utils'
import { X, Plus, Trash2, Check, NotebookPen } from 'lucide-react'

// <input type="datetime-local"> works in the browser's local time (WIB) without a
// timezone; these convert to/from that format.
function toLocalInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
const localToISO = (v: string) => new Date(v).toISOString()

type ItemRow = { menu_item_id: number; quantity: number }

export default function ManualTransactionModal({ onClose, onSaved }: { onClose: () => void; onSaved: (status: 'completed' | 'active') => void }) {
  const qc = useQueryClient()
  const { data: booking } = useQuery({ queryKey: ['bookings'], queryFn: bookingsApi.page })
  const { data: menu } = useQuery({ queryKey: ['menu'], queryFn: menuApi.list })

  const now = new Date()
  const [status, setStatus] = useState<'completed' | 'active'>('completed')
  const [tableId, setTableId] = useState('')
  const [customerId, setCustomerId] = useState('') // '' = not chosen, 'new' = type a new one
  const [newName, setNewName] = useState('')
  const [newPhone, setNewPhone] = useState('')
  const [tier, setTier] = useState(1)
  const [billingType, setBillingType] = useState<'open' | 'fixed'>('open')
  const [hours, setHours] = useState(1)
  const [minutes, setMinutes] = useState(0)
  const [startedAt, setStartedAt] = useState(toLocalInput(new Date(now.getTime() - 60 * 60 * 1000)))
  const [endedAt, setEndedAt] = useState(toLocalInput(now))
  const [overrideCharge, setOverrideCharge] = useState<string | null>(null)
  const [paymentMethod, setPaymentMethod] = useState('cash')
  const [items, setItems] = useState<ItemRow[]>([])
  const [pickItem, setPickItem] = useState('')
  const [pickQty, setPickQty] = useState(1)
  const [error, setError] = useState('')

  const tables = booking?.tables ?? []
  const table = tables.find((t) => t.id === Number(tableId))
  const priceLabels = booking?.price_labels ?? []
  const tiers = table
    ? [table.price1, table.price2, table.price3]
        .map((price, i) => ({ tier: i + 1, label: priceLabels[i] ?? `Harga ${i + 1}`, price }))
        .filter((t) => t.price > 0)
    : []
  const rate = tiers.find((t) => t.tier === tier)?.price ?? tiers[0]?.price ?? 0
  const durationMinutes = hours * 60 + minutes
  const menuItems = menu?.items ?? []

  // Same formula as the server: minutes × rate, rounded up to Rp 1.000.
  const autoCharge = useMemo(() => {
    if (status !== 'completed' || !rate) return 0
    const mins = billingType === 'fixed'
      ? durationMinutes
      : (new Date(endedAt).getTime() - new Date(startedAt).getTime()) / 60000
    if (!(mins > 0)) return 0
    return Math.ceil(((mins / 60) * rate) / 1000) * 1000
  }, [status, rate, billingType, durationMinutes, startedAt, endedAt])

  const tableCharge = overrideCharge !== null && overrideCharge !== '' ? Number(overrideCharge) : autoCharge
  const fnb = items.reduce((sum, r) => sum + (menuItems.find((m) => m.id === r.menu_item_id)?.price ?? 0) * r.quantity, 0)

  const save = useMutation({
    mutationFn: () => {
      const input: ManualSessionInput = {
        table_id: Number(tableId),
        price_tier: tiers.some((t) => t.tier === tier) ? tier : tiers[0]?.tier ?? 1,
        billing_type: billingType,
        duration_minutes: billingType === 'fixed' ? durationMinutes : 0,
        started_at: localToISO(startedAt),
        status,
        items,
      }
      if (customerId === 'new') {
        input.customer_name = newName.trim()
        input.customer_phone = newPhone.trim()
      } else {
        input.customer_id = Number(customerId)
      }
      if (status === 'completed') {
        input.ended_at = localToISO(endedAt)
        input.payment_method = paymentMethod
        if (overrideCharge !== null && overrideCharge !== '') input.table_charge = Number(overrideCharge)
      }
      return paymentsApi.manual(input)
    },
    onSuccess: () => {
      for (const key of ['payments', 'bookings', 'dashboard', 'menu', 'reports', 'targets']) qc.invalidateQueries({ queryKey: [key] })
      onSaved(status)
    },
    onError: (e: Error) => setError(e.message),
  })

  const submit = () => {
    setError('')
    if (!tableId) return setError('Pilih meja')
    if (!customerId) return setError('Pilih customer atau isi customer baru')
    if (customerId === 'new' && !newName.trim()) return setError('Isi nama customer')
    if (!startedAt) return setError('Isi jam mulai')
    if (billingType === 'fixed' && durationMinutes <= 0) return setError('Isi durasi')
    if (status === 'completed') {
      if (!endedAt) return setError('Isi jam selesai')
      if (new Date(endedAt) <= new Date(startedAt)) return setError('Jam selesai harus setelah jam mulai')
    }
    save.mutate()
  }

  const addItem = () => {
    const id = Number(pickItem)
    if (!id || pickQty <= 0) return
    setItems((prev) => {
      const existing = prev.find((r) => r.menu_item_id === id)
      return existing
        ? prev.map((r) => (r.menu_item_id === id ? { ...r, quantity: r.quantity + pickQty } : r))
        : [...prev, { menu_item_id: id, quantity: pickQty }]
    })
    setPickItem('')
    setPickQty(1)
  }

  const freeTables = tables.filter((t) => t.status === 'available')
  const tableOptions = status === 'active' ? freeTables : tables

  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm sm:p-4">
      <div className="card w-full sm:max-w-lg p-5 sm:p-6 space-y-4 max-h-[92vh] overflow-y-auto rounded-2xl rounded-b-none sm:rounded-b-2xl">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="flex items-center gap-2 text-base font-semibold text-white"><NotebookPen className="h-4 w-4 text-brand-400" /> Input transaksi meja</h2>
            <p className="text-sm text-gray-500">Untuk transaksi yang dicatat manual</p>
          </div>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>

        {/* Status */}
        <div className="grid grid-cols-2 gap-2">
          {([['completed', 'Sudah selesai'], ['active', 'Masih berjalan']] as const).map(([v, label]) => (
            <button
              key={v}
              type="button"
              onClick={() => { setStatus(v); setError('') }}
              className={`rounded-lg border px-3 py-2.5 text-sm font-medium transition-colors ${
                status === v ? 'border-brand-500 bg-brand-600/20 text-brand-400' : 'border-gray-700 bg-gray-800 text-gray-400 hover:border-gray-600'
              }`}
            >
              {label}
            </button>
          ))}
        </div>
        {status === 'active' && (
          <p className="text-xs text-gray-500 -mt-2">Sesi lanjut berjalan dari jam mulai; meja jadi terpakai. Tambah makanan dan selesaikan seperti biasa.</p>
        )}

        {/* Table + customer */}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label className="label">Meja</label>
            <select className="input w-full" value={tableId} onChange={(e) => { setTableId(e.target.value); setTier(1) }}>
              <option value="">— Pilih meja —</option>
              {tableOptions.map((t) => <option key={t.id} value={t.id}>{t.name}{t.status !== 'available' ? ' (terpakai)' : ''}</option>)}
            </select>
            {status === 'active' && freeTables.length === 0 && <p className="text-xs text-yellow-400 mt-1">Tidak ada meja kosong</p>}
          </div>
          <div>
            <label className="label">Customer</label>
            <select className="input w-full" value={customerId} onChange={(e) => setCustomerId(e.target.value)}>
              <option value="">— Pilih customer —</option>
              <option value="new">+ Customer baru</option>
              {(booking?.customers ?? []).map((c) => <option key={c.id} value={c.id}>{c.name}{c.phone ? ` (${c.phone})` : ''}</option>)}
            </select>
          </div>
        </div>
        {customerId === 'new' && (
          <div className="grid grid-cols-2 gap-2">
            <input className="input w-full" placeholder="Nama" value={newName} onChange={(e) => setNewName(e.target.value)} />
            <input className="input w-full" placeholder="No. HP (opsional)" inputMode="tel" value={newPhone} onChange={(e) => setNewPhone(e.target.value)} />
          </div>
        )}

        {/* Price tier */}
        {table && (
          <div>
            <label className="label">Harga</label>
            <div className="grid grid-cols-3 gap-2">
              {tiers.map((t) => (
                <button
                  key={t.tier}
                  type="button"
                  onClick={() => setTier(t.tier)}
                  className={`rounded-lg border px-2 py-2 text-left text-xs transition-colors ${
                    tier === t.tier ? 'border-brand-500 bg-brand-600/20 text-brand-300' : 'border-gray-700 bg-gray-800 text-gray-400 hover:border-gray-600'
                  }`}
                >
                  <span className="block font-medium">{t.label}</span>
                  <span className="text-gray-300">{formatRp(t.price)}/jam</span>
                </button>
              ))}
            </div>
          </div>
        )}

        {/* Billing */}
        <div>
          <label className="label">Billing</label>
          <div className="grid grid-cols-2 gap-2">
            {(['open', 'fixed'] as const).map((b) => (
              <button
                key={b}
                type="button"
                onClick={() => setBillingType(b)}
                className={`rounded-lg border px-3 py-2 text-sm transition-colors ${
                  billingType === b ? 'border-brand-500 bg-brand-600/20 text-brand-400' : 'border-gray-700 bg-gray-800 text-gray-400 hover:border-gray-600'
                }`}
              >
                {b === 'open' ? 'Open' : 'Fixed duration'}
              </button>
            ))}
          </div>
          {billingType === 'fixed' && (
            <div className="mt-2 flex items-center gap-2">
              <input className="input w-20 text-center" type="number" min="0" value={hours} onChange={(e) => setHours(Math.max(0, Number(e.target.value)))} />
              <span className="text-xs text-gray-500">jam</span>
              <input className="input w-20 text-center" type="number" min="0" max="59" value={minutes} onChange={(e) => setMinutes(Math.max(0, Math.min(59, Number(e.target.value))))} />
              <span className="text-xs text-gray-500">menit</span>
            </div>
          )}
        </div>

        {/* Times */}
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label className="label">Jam mulai</label>
            <input className="input w-full" type="datetime-local" value={startedAt} max={toLocalInput(now)} onChange={(e) => setStartedAt(e.target.value)} />
          </div>
          {status === 'completed' && (
            <div>
              <label className="label">Jam selesai</label>
              <input className="input w-full" type="datetime-local" value={endedAt} max={toLocalInput(now)} onChange={(e) => setEndedAt(e.target.value)} />
            </div>
          )}
        </div>

        {/* F&B */}
        <div>
          <label className="label">Makanan, minuman & retail</label>
          <div className="flex gap-2">
            <select className="input min-w-0 flex-1" value={pickItem} onChange={(e) => setPickItem(e.target.value)}>
              <option value="">— Pilih menu —</option>
              {groupMenuItems(menuItems).map(([group, list]) => (
                <optgroup key={group} label={group}>
                  {list.map((m) => <option key={m.id} value={m.id}>{m.name} · {formatRp(m.price)}</option>)}
                </optgroup>
              ))}
            </select>
            <input className="input w-16 text-center" type="number" min="1" value={pickQty} onChange={(e) => setPickQty(Math.max(1, Number(e.target.value)))} />
            <button type="button" className="btn-secondary" onClick={addItem} aria-label="Tambah menu"><Plus className="h-4 w-4" /></button>
          </div>
          {items.length > 0 && (
            <div className="mt-2 divide-y divide-gray-800 rounded-lg border border-gray-800">
              {items.map((r) => {
                const m = menuItems.find((x) => x.id === r.menu_item_id)
                return (
                  <div key={r.menu_item_id} className="flex items-center justify-between px-3 py-2 text-sm">
                    <span className="text-gray-200">{r.quantity}× {m?.name}</span>
                    <span className="flex items-center gap-2">
                      <span className="text-gray-300">{formatRp((m?.price ?? 0) * r.quantity)}</span>
                      <button type="button" onClick={() => setItems((prev) => prev.filter((x) => x.menu_item_id !== r.menu_item_id))} className="text-gray-500 hover:text-red-400" aria-label={`Hapus ${m?.name}`}>
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </span>
                  </div>
                )
              })}
            </div>
          )}
        </div>

        {/* Payment + totals (finished only) */}
        {status === 'completed' && (
          <>
            <div>
              <label className="label">Metode pembayaran</label>
              <div className="grid grid-cols-3 gap-2">
                {(['cash', 'qris', 'transfer'] as const).map((m) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setPaymentMethod(m)}
                    className={`rounded-lg border px-3 py-2 text-sm transition-colors ${
                      paymentMethod === m ? 'border-brand-500 bg-brand-600/20 text-brand-400' : 'border-gray-700 bg-gray-800 text-gray-400 hover:border-gray-600'
                    }`}
                  >
                    {m === 'cash' ? 'Cash' : m === 'qris' ? 'QRIS' : 'Transfer'}
                  </button>
                ))}
              </div>
            </div>

            <div className="rounded-lg bg-gray-800/50 p-3 space-y-2 text-sm">
              <div className="flex items-center justify-between gap-2">
                <span className="text-gray-400">Biaya meja</span>
                {overrideCharge === null ? (
                  <span className="flex items-center gap-2">
                    <span className="text-white">{formatRp(autoCharge)}</span>
                    <button type="button" className="text-xs text-brand-400 hover:underline" onClick={() => setOverrideCharge('')}>ubah</button>
                  </span>
                ) : (
                  <span className="flex items-center gap-2">
                    <input className="input w-32 text-right" type="number" min="0" step="1000" placeholder={String(autoCharge)} value={overrideCharge} onChange={(e) => setOverrideCharge(e.target.value)} autoFocus />
                    <button type="button" className="text-xs text-gray-500 hover:underline" onClick={() => setOverrideCharge(null)}>otomatis</button>
                  </span>
                )}
              </div>
              <div className="flex justify-between"><span className="text-gray-400">F&B & Retail</span><span className="text-white">{formatRp(fnb)}</span></div>
              <div className="flex justify-between border-t border-gray-700 pt-2 font-semibold"><span className="text-gray-200">Total</span><span className="text-brand-400">{formatRp(tableCharge + fnb)}</span></div>
            </div>
          </>
        )}

        {error && <p className="text-sm text-red-400">{error}</p>}

        <div className="flex gap-2">
          <button className="btn-secondary flex-1" onClick={onClose} disabled={save.isPending}>Batal</button>
          <button className="btn-primary flex-1" onClick={submit} disabled={save.isPending}>
            <Check className="h-4 w-4" /> {save.isPending ? 'Menyimpan…' : status === 'completed' ? 'Simpan transaksi' : 'Mulai sesi'}
          </button>
        </div>
      </div>
    </div>
  )
}
