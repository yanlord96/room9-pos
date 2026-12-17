import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { menuApi, type MenuItem } from '@/lib/api'
import { formatRp } from '@/lib/utils'
import { useAuth } from '@/hooks/useAuth'
import { Plus, Pencil, Trash2, X, Check, UtensilsCrossed, Package, Layers, ShoppingBag, ArrowRightLeft, Undo2 } from 'lucide-react'

type ComboRow = { component_id: string; quantity: string }
type FormState = {
  id?: number
  name: string
  category: string
  kind: 'fnb' | 'retail'
  price: string
  is_available: boolean
  stock: string
  cost: string
  isCombo: boolean
  components: ComboRow[]
}

// The same page serves two sidebar sections: Menu (F&B) and Retail (gloves, vapes,
// cues, chalk…). Retail items are reported as their own income stream.
export default function MenuPage({ kind = 'fnb' }: { kind?: 'fnb' | 'retail' }) {
  const retail = kind === 'retail'
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState | null>(null)
  const [deleteId, setDeleteId] = useState<number | null>(null)
  const { isAdmin } = useAuth()
  const [moving, setMoving] = useState(false)

  const { data, isLoading } = useQuery({ queryKey: ['menu'], queryFn: menuApi.list })

  const save = useMutation({
    mutationFn: () => {
      const isCombo = form!.isCombo
      const components = isCombo
        ? form!.components
            .filter((c) => c.component_id)
            .map((c) => ({ component_id: Number(c.component_id), quantity: Number(c.quantity) || 1 }))
        : []
      const payload = {
        name: form!.name,
        category: form!.category,
        // F&B vs Retail decides which report stream the sales go to; admin only.
        ...(form!.id ? {} : { kind: form!.kind }),
        price: Number(form!.price),
        is_available: form!.is_available,
        stock: isCombo ? -1 : form!.stock === '' ? -1 : Number(form!.stock),
        // Modal is admin-only; a combo's modal is the sum of its ingredients.
        ...(isAdmin && !isCombo ? { cost: form!.cost === '' ? 0 : Number(form!.cost) } : {}),
        components,
      }
      return form!.id ? menuApi.update(form!.id, payload) : menuApi.create(payload)
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['menu'] }); setForm(null) },
  })

  // Retail page: send an item back to the Menu (F&B) section.
  const moveBack = useMutation({
    mutationFn: (id: number) => menuApi.setKind([id], 'fnb'),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['menu'] }),
  })

  const del = useMutation({
    mutationFn: (id: number) => menuApi.delete(id),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['menu'] }); setDeleteId(null) },
  })

  const allItems = data?.items ?? []
  const items = allItems.filter((i) => (i.kind === 'retail' ? 'retail' : 'fnb') === kind)
  const byCategory = items.reduce<Record<string, MenuItem[]>>((acc, item) => {
    if (!acc[item.category]) acc[item.category] = []
    acc[item.category].push(item)
    return acc
  }, {})

  const blankForm = (): FormState => ({ name: '', category: '', kind, price: '', is_available: true, stock: '', cost: '', isCombo: false, components: [] })
  const editFormState = (item: MenuItem): FormState => ({
    id: item.id,
    name: item.name,
    category: item.category,
    kind: item.kind === 'retail' ? 'retail' : 'fnb',
    price: String(item.price),
    is_available: item.is_available,
    stock: item.stock === -1 ? '' : String(item.stock),
    cost: item.cost ? String(item.cost) : '',
    isCombo: item.is_combo,
    components: (item.components ?? []).map((c) => ({ component_id: String(c.component_id), quantity: String(c.quantity) })),
  })

  return (
    <div className="p-6 space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold text-white">{retail ? 'Retail' : 'Menu'}</h1>
          <p className="text-sm text-gray-500">{items.length} items</p>
        </div>
        <div className="flex items-center gap-2">
          {retail && isAdmin && (
            <button className="btn-secondary" onClick={() => setMoving(true)} title="Pindahkan barang yang terlanjur ada di Menu">
              <ArrowRightLeft className="h-4 w-4" /> Pindahkan dari Menu
            </button>
          )}
          <button className="btn-primary" onClick={() => setForm(blankForm())}>
            <Plus className="h-4 w-4" /> Add Item
          </button>
        </div>
      </div>

      {isLoading ? (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4 animate-pulse">
          {Array.from({ length: 8 }).map((_, i) => <div key={i} className="card h-28" />)}
        </div>
      ) : items.length === 0 ? (
        <div className="card flex flex-col items-center justify-center py-16 text-gray-600">
          {retail ? <ShoppingBag className="h-10 w-10 mb-3 opacity-30" /> : <UtensilsCrossed className="h-10 w-10 mb-3 opacity-30" />}
          <p>{retail ? 'Belum ada barang retail (sarung tangan, vape, stik, kapur…)' : 'No menu items yet'}</p>
        </div>
      ) : (
        Object.entries(byCategory).map(([cat, catItems]) => (
          <div key={cat}>
            <p className="text-xs font-semibold text-gray-400 uppercase tracking-wide mb-3">{cat}</p>
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
              {catItems.map((item) => (
                <div key={item.id} className={`card p-4 ${!item.is_available ? 'opacity-50' : ''}`}>
                  <div className="flex items-start justify-between mb-2">
                    <span className={item.is_available ? 'badge-green' : 'badge-gray'}>
                      {item.is_available ? 'Available' : 'Unavailable'}
                    </span>
                    {item.stock !== -1 && (
                      <span className={`text-xs font-semibold px-2 py-0.5 rounded-full flex items-center gap-1 ${
                        item.stock === 0 ? 'bg-red-900/40 text-red-400' :
                        item.stock <= 5 ? 'bg-yellow-900/40 text-yellow-400' :
                        'bg-gray-800 text-gray-400'
                      }`}>
                        <Package className="h-3 w-3" />{item.stock}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-1.5 mb-1">
                    <p className="text-sm font-semibold text-white leading-tight">{item.name}</p>
                    {item.is_combo && (
                      <span className="shrink-0 inline-flex items-center gap-0.5 text-[10px] font-semibold px-1.5 py-0.5 rounded bg-brand-600/20 text-brand-400">
                        <Layers className="h-2.5 w-2.5" /> Combo
                      </span>
                    )}
                    {item.kind === 'retail' && !retail && (
                      <span className="shrink-0 text-[10px] font-semibold px-1.5 py-0.5 rounded bg-sky-900/40 text-sky-400">Retail</span>
                    )}
                  </div>
                  <p className="text-sm font-bold text-brand-400">{formatRp(item.price)}</p>
                  {isAdmin && (
                    <p className="text-[11px] text-gray-500">
                      {item.cost ? <>Modal {formatRp(item.cost)} · Untung {formatRp(item.price - item.cost)}</> : 'Modal belum diisi'}
                    </p>
                  )}
                  {item.is_combo && item.components && item.components.length > 0 && (
                    <p className="text-[11px] text-gray-500 mt-1 leading-snug">
                      {item.components.map((c) => `${c.quantity}× ${c.name}`).join(', ')}
                    </p>
                  )}
                  <div className="flex gap-1 mt-3">
                    <button
                      onClick={() => setForm(editFormState(item))}
                      className="btn-ghost btn-sm flex-1 justify-center"
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </button>
                    {retail && isAdmin && (
                      <button
                        onClick={() => moveBack.mutate(item.id)}
                        disabled={moveBack.isPending}
                        className="btn-ghost btn-sm flex-1 justify-center"
                        title="Kembalikan ke Menu (F&B)"
                      >
                        <Undo2 className="h-3.5 w-3.5" />
                      </button>
                    )}
                    <button
                      onClick={() => setDeleteId(item.id)}
                      className="btn-ghost btn-sm flex-1 justify-center text-red-500 hover:text-red-400"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        ))
      )}

      {moving && (
        <MoveToRetailModal
          candidates={allItems.filter((i) => i.kind !== 'retail')}
          onClose={() => setMoving(false)}
        />
      )}

      {form !== null && (
        <Modal title={form.id ? 'Edit Item' : retail ? 'Barang Retail Baru' : 'New Menu Item'} onClose={() => setForm(null)}>
          <form onSubmit={(e) => { e.preventDefault(); save.mutate() }} className="space-y-4">
            <div>
              <label className="label">Name *</label>
              <input className="input" required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            </div>
            <div>
              <label className="label">Category *</label>
              <input className="input" required value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} placeholder={retail ? 'Aksesoris, Vape, Stik…' : 'Food, Drinks, Snacks…'} />
            </div>
            <div>
              <label className="label">Price (IDR) *</label>
              <input className="input" required type="number" min="0" value={form.price} onChange={(e) => setForm({ ...form, price: e.target.value })} />
            </div>
            {isAdmin && !form.isCombo && (
              <div>
                <label className="label">Modal (IDR)</label>
                <input className="input" type="number" min="0" placeholder="Harga beli / biaya per item" value={form.cost} onChange={(e) => setForm({ ...form, cost: e.target.value })} />
                {form.cost !== '' && form.price !== '' && (
                  <p className="text-xs text-gray-500 mt-1">Untung per item: {formatRp(Number(form.price) - Number(form.cost))}</p>
                )}
              </div>
            )}
            {isAdmin && form.isCombo && (
              <p className="text-xs text-gray-500">
                Modal combo = jumlah modal bahan:{' '}
                {formatRp(form.components.reduce((sum, r) => {
                  const it = allItems.find((i) => i.id === Number(r.component_id))
                  return sum + (it?.cost ?? 0) * (Number(r.quantity) || 1)
                }, 0))}
              </p>
            )}

            {/* Combo toggle (F&B only) */}
            {(!retail || form.isCombo) && <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={form.isCombo}
                onChange={(e) => setForm({ ...form, isCombo: e.target.checked, components: e.target.checked && form.components.length === 0 ? [{ component_id: '', quantity: '1' }] : form.components })}
                className="rounded"
              />
              <span className="text-sm text-gray-300">This is a combo (made from other items)</span>
            </label>}

            {form.isCombo ? (
              <ComboEditor
                rows={form.components}
                candidates={allItems.filter((i) => !i.is_combo && i.id !== form.id)}
                onChange={(components) => setForm({ ...form, components })}
              />
            ) : (
              <div>
                <label className="label">Stock</label>
                <input
                  className="input"
                  type="number"
                  min="0"
                  placeholder="Kosongkan = unlimited"
                  value={form.stock}
                  onChange={(e) => setForm({ ...form, stock: e.target.value })}
                />
                <p className="text-xs text-gray-600 mt-1">Kosongkan jika tidak ingin tracking stok</p>
              </div>
            )}

            <label className="flex items-center gap-2 cursor-pointer">
              <input type="checkbox" checked={form.is_available} onChange={(e) => setForm({ ...form, is_available: e.target.checked })} className="rounded" />
              <span className="text-sm text-gray-300">Available for ordering</span>
            </label>
            {save.isError && <p className="text-sm text-red-400">{save.error.message}</p>}
            <div className="flex gap-2">
              <button type="button" className="btn-secondary flex-1" onClick={() => setForm(null)}>Cancel</button>
              <button type="submit" className="btn-primary flex-1" disabled={save.isPending}>
                <Check className="h-4 w-4" />{save.isPending ? 'Saving…' : 'Save'}
              </button>
            </div>
          </form>
        </Modal>
      )}

      {deleteId !== null && (
        <Modal title="Delete menu item?" onClose={() => setDeleteId(null)}>
          <p className="text-sm text-gray-400 mb-4">Barang akan hilang dari menu. Penjualan lamanya tetap ada di laporan.</p>
          {del.isError && <p className="text-xs text-red-400 mb-3">{del.error.message}</p>}
          <div className="flex gap-2">
            <button className="btn-secondary flex-1" onClick={() => setDeleteId(null)}>Cancel</button>
            <button className="btn-danger flex-1" disabled={del.isPending} onClick={() => del.mutate(deleteId)}>
              {del.isPending ? 'Deleting…' : 'Delete'}
            </button>
          </div>
        </Modal>
      )}
    </div>
  )
}

function ComboEditor({ rows, candidates, onChange }: {
  rows: ComboRow[]
  candidates: MenuItem[]
  onChange: (rows: ComboRow[]) => void
}) {
  const update = (i: number, patch: Partial<ComboRow>) => onChange(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))
  const remove = (i: number) => onChange(rows.filter((_, j) => j !== i))
  const add = () => onChange([...rows, { component_id: '', quantity: '1' }])

  return (
    <div>
      <label className="label">Ingredients</label>
      <p className="text-xs text-gray-600 mb-2">Ordering this combo deducts stock from each ingredient.</p>
      <div className="space-y-2">
        {rows.map((row, i) => (
          <div key={i} className="flex items-center gap-2">
            <select
              className="input flex-1 min-w-0"
              value={row.component_id}
              onChange={(e) => update(i, { component_id: e.target.value })}
            >
              <option value="">— Choose item —</option>
              {candidates.map((c) => (
                <option key={c.id} value={c.id}>{c.name}</option>
              ))}
            </select>
            <input
              className="input w-16 text-center shrink-0"
              type="number"
              min="1"
              value={row.quantity}
              onChange={(e) => update(i, { quantity: e.target.value })}
            />
            <button type="button" onClick={() => remove(i)} className="btn-ghost btn-sm p-1.5 text-red-500 hover:text-red-400 shrink-0">
              <X className="h-4 w-4" />
            </button>
          </div>
        ))}
      </div>
      <button type="button" onClick={add} className="btn-secondary btn-sm mt-2">
        <Plus className="h-3.5 w-3.5" /> Add ingredient
      </button>
    </div>
  )
}

function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: React.ReactNode }) {
  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm sm:p-4">
      <div className="card w-full sm:max-w-sm p-5 sm:p-6 max-h-[90vh] overflow-y-auto rounded-2xl rounded-b-none sm:rounded-b-2xl">
        <div className="flex items-center justify-between mb-4">
          <h2 className="text-base font-semibold text-white">{title}</h2>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>
        {children}
      </div>
    </div>
  )
}

// Picks items that are still in the Menu (F&B) section — gloves, vapes, cues… —
// and moves them to Retail. Their past sales move to Retail in the reports too.
function MoveToRetailModal({ candidates, onClose }: { candidates: MenuItem[]; onClose: () => void }) {
  const qc = useQueryClient()
  const [picked, setPicked] = useState<number[]>([])
  const [q, setQ] = useState('')
  const shown = candidates.filter((i) => `${i.name} ${i.category}`.toLowerCase().includes(q.toLowerCase()))
  const move = useMutation({
    mutationFn: () => menuApi.setKind(picked, 'retail'),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['menu'] }); onClose() },
  })
  const toggle = (id: number) => setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]))

  return (
    <Modal title="Pindahkan dari Menu ke Retail" onClose={onClose}>
      <div className="space-y-3">
        <input className="input" placeholder="Cari barang…" value={q} onChange={(e) => setQ(e.target.value)} autoFocus />
        <div className="max-h-80 overflow-y-auto divide-y divide-gray-800 rounded-lg border border-gray-800">
          {shown.length === 0 ? (
            <p className="px-3 py-6 text-center text-sm text-gray-600">Tidak ada barang</p>
          ) : shown.map((i) => (
            <label key={i.id} className="flex cursor-pointer items-center gap-3 px-3 py-2 text-sm hover:bg-gray-800/50">
              <input type="checkbox" className="rounded" checked={picked.includes(i.id)} onChange={() => toggle(i.id)} />
              <span className="flex-1 text-white">{i.name}</span>
              <span className="text-xs text-gray-500">{i.category}</span>
              <span className="w-24 text-right text-gray-400">{formatRp(i.price)}</span>
            </label>
          ))}
        </div>
        <p className="text-[11px] text-gray-500">Penjualan lama barang yang dipindah juga ikut pindah ke Retail di laporan, dan tidak lagi dihitung ke target F&B.</p>
        {move.isError && <p className="text-xs text-red-400">{move.error.message}</p>}
        <div className="flex gap-3">
          <button type="button" className="btn-secondary flex-1" onClick={onClose}>Batal</button>
          <button type="button" className="btn-primary flex-1" disabled={picked.length === 0 || move.isPending} onClick={() => move.mutate()}>
            <ArrowRightLeft className="h-4 w-4" /> Pindahkan {picked.length > 0 ? `(${picked.length})` : ''}
          </button>
        </div>
      </div>
    </Modal>
  )
}
