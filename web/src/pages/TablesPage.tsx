import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { tablesApi, settingsApi, type PoolTable } from '@/lib/api'
import { formatRp } from '@/lib/utils'
import { Plus, Pencil, Trash2, X, Check, Table2, Tag, Coins } from 'lucide-react'

type FormState = { id?: number; name: string; price1: string; price2: string; price3: string }

const DEFAULT_LABELS = ['Siang', 'Malam', 'Open']

export default function TablesPage() {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState | null>(null)
  const [deleteId, setDeleteId] = useState<number | null>(null)
  const [editLabels, setEditLabels] = useState(false)
  const [bulkPrice, setBulkPrice] = useState(false)

  const { data, isLoading } = useQuery({ queryKey: ['tables'], queryFn: tablesApi.list, staleTime: 0 })
  const { data: settings } = useQuery({ queryKey: ['settings'], queryFn: settingsApi.get })
  const labels = settings?.price_labels ?? DEFAULT_LABELS

  const save = useMutation({
    mutationFn: () => {
      const payload = {
        name: form!.name,
        price1: Number(form!.price1) || 0,
        price2: Number(form!.price2) || 0,
        price3: Number(form!.price3) || 0,
      }
      return form!.id ? tablesApi.update(form!.id, payload) : tablesApi.create(payload)
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['tables'] }); setForm(null) },
  })

  const del = useMutation({
    mutationFn: (id: number) => tablesApi.delete(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['tables'] })
      qc.invalidateQueries({ queryKey: ['bookings'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      setDeleteId(null)
    },
  })

  const tables = data?.tables ?? []
  const blankForm = (): FormState => ({ name: '', price1: '', price2: '', price3: '' })
  const editForm = (t: PoolTable): FormState => ({
    id: t.id, name: t.name,
    price1: t.price1 ? String(t.price1) : '',
    price2: t.price2 ? String(t.price2) : '',
    price3: t.price3 ? String(t.price3) : '',
  })

  return (
    <div className="p-6 space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold text-white">Pool Tables</h1>
          <p className="text-sm text-gray-500">{tables.length} tables</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <button className="btn-secondary" onClick={() => setEditLabels(true)}>
            <Tag className="h-4 w-4" /> Price names
          </button>
          <button className="btn-secondary" onClick={() => setBulkPrice(true)}>
            <Coins className="h-4 w-4" /> Set all prices
          </button>
          <button className="btn-primary" onClick={() => setForm(blankForm())}>
            <Plus className="h-4 w-4" /> Add Table
          </button>
        </div>
      </div>

      {isLoading ? (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4 animate-pulse">
          {Array.from({ length: 4 }).map((_, i) => <div key={i} className="card h-44" />)}
        </div>
      ) : tables.length === 0 ? (
        <div className="card flex flex-col items-center justify-center py-16 text-gray-600">
          <Table2 className="h-10 w-10 mb-3 opacity-30" />
          <p>No tables yet</p>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-4">
          {tables.map((t) => (
            <TableCard key={t.id} table={t} labels={labels} onEdit={() => setForm(editForm(t))} onDelete={() => setDeleteId(t.id)} />
          ))}
        </div>
      )}

      {form !== null && (
        <Modal title={form.id ? 'Edit Table' : 'New Table'} onClose={() => setForm(null)}>
          <form onSubmit={(e) => { e.preventDefault(); save.mutate() }} className="space-y-4">
            <div>
              <label className="label">Table Name *</label>
              <input className="input" required value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="Table A" />
            </div>
            <div>
              <label className="label">Price options (IDR / hour)</label>
              <div className="space-y-2">
                <PriceInput label={labels[0] ?? DEFAULT_LABELS[0]} required value={form.price1} onChange={(v) => setForm({ ...form, price1: v })} placeholder="50000" />
                <PriceInput label={labels[1] ?? DEFAULT_LABELS[1]} value={form.price2} onChange={(v) => setForm({ ...form, price2: v })} placeholder="35000" />
                <PriceInput label={labels[2] ?? DEFAULT_LABELS[2]} value={form.price3} onChange={(v) => setForm({ ...form, price3: v })} placeholder="30000" />
              </div>
              <p className="text-xs text-gray-600 mt-1.5">Leave a price at 0 to hide that option for this table.</p>
            </div>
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

      {editLabels && <LabelsModal current={labels} onClose={() => setEditLabels(false)} />}

      {bulkPrice && <BulkPriceModal labels={labels} tableCount={tables.length} onClose={() => setBulkPrice(false)} />}

      {deleteId !== null && (
        <Modal title="Delete table?" onClose={() => setDeleteId(null)}>
          <p className="text-sm text-gray-400 mb-4">
            A table that has never been used is deleted permanently. A table with past
            bookings is <span className="text-gray-200">archived</span> instead — hidden from
            booking, but kept in your reports. Occupied tables can't be removed.
          </p>
          {del.isError && <p className="text-sm text-red-400 mb-2">{del.error.message}</p>}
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

function PriceInput({ label, value, onChange, placeholder, required }: {
  label: string; value: string; onChange: (v: string) => void; placeholder?: string; required?: boolean
}) {
  return (
    <div className="flex items-center gap-2">
      <span className="w-24 shrink-0 text-sm text-gray-400 truncate">{label}</span>
      <input className="input flex-1" type="number" min="0" required={required} value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} />
    </div>
  )
}

function TableCard({ table, labels, onEdit, onDelete }: { table: PoolTable; labels: string[]; onEdit: () => void; onDelete: () => void }) {
  const occupied = table.status === 'occupied'
  const tiers = [table.price1, table.price2, table.price3]
    .map((price, i) => ({ label: labels[i] ?? DEFAULT_LABELS[i], price }))
    .filter((t) => t.price > 0)

  return (
    <div className={`card p-5 ${occupied ? 'border-yellow-700/40' : ''}`}>
      <div className="flex items-start justify-between mb-3">
        <div className={`rounded-lg p-2 ${occupied ? 'bg-yellow-900/30' : 'bg-green-900/20'}`}>
          <Table2 className={`h-5 w-5 ${occupied ? 'text-yellow-400' : 'text-green-400'}`} />
        </div>
        <span className={occupied ? 'badge-yellow' : 'badge-green'}>{occupied ? 'Occupied' : 'Free'}</span>
      </div>
      <p className="text-base font-bold text-white mb-2">{table.name}</p>
      <div className="space-y-1 border-t border-gray-800 pt-2">
        {tiers.map((t, i) => (
          <div key={i} className="flex items-center justify-between">
            <span className="text-xs text-gray-400 truncate">{t.label}</span>
            <span className="text-xs font-medium text-gray-200">{formatRp(t.price)}</span>
          </div>
        ))}
      </div>
      <div className="flex gap-1 mt-4">
        <button onClick={onEdit} className="btn-ghost btn-sm flex-1 justify-center" disabled={occupied}>
          <Pencil className="h-3.5 w-3.5" />
        </button>
        <button onClick={onDelete} className="btn-ghost btn-sm flex-1 justify-center text-red-500 hover:text-red-400" disabled={occupied}>
          <Trash2 className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  )
}

function LabelsModal({ current, onClose }: { current: string[]; onClose: () => void }) {
  const qc = useQueryClient()
  const [values, setValues] = useState<string[]>([
    current[0] ?? DEFAULT_LABELS[0],
    current[1] ?? DEFAULT_LABELS[1],
    current[2] ?? DEFAULT_LABELS[2],
  ])

  const save = useMutation({
    mutationFn: () => settingsApi.update(values.map((v) => v.trim())),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['settings'] })
      qc.invalidateQueries({ queryKey: ['bookings'] })
      onClose()
    },
  })

  return (
    <Modal title="Price names" onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save.mutate() }} className="space-y-3">
        <p className="text-xs text-gray-500">These names apply to every table. Each table sets its own amounts.</p>
        {values.map((v, i) => (
          <div key={i}>
            <label className="label">Option {i + 1}</label>
            <input className="input" required value={v} onChange={(e) => setValues(values.map((x, j) => (j === i ? e.target.value : x)))} />
          </div>
        ))}
        {save.isError && <p className="text-sm text-red-400">{save.error.message}</p>}
        <div className="flex gap-2 pt-1">
          <button type="button" className="btn-secondary flex-1" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn-primary flex-1" disabled={save.isPending}>
            <Check className="h-4 w-4" />{save.isPending ? 'Saving…' : 'Save'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

function BulkPriceModal({ labels, tableCount, onClose }: { labels: string[]; tableCount: number; onClose: () => void }) {
  const qc = useQueryClient()
  const [values, setValues] = useState(['', '', ''])

  const save = useMutation({
    mutationFn: () => {
      const data: { price1?: number; price2?: number; price3?: number } = {}
      if (values[0] !== '') data.price1 = Number(values[0])
      if (values[1] !== '') data.price2 = Number(values[1])
      if (values[2] !== '') data.price3 = Number(values[2])
      return tablesApi.bulkPrice(data)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['tables'] })
      qc.invalidateQueries({ queryKey: ['bookings'] })
      qc.invalidateQueries({ queryKey: ['dashboard'] })
      onClose()
    },
  })

  const nothingFilled = values.every((v) => v === '')

  return (
    <Modal title="Set prices for all tables" onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); if (!nothingFilled) save.mutate() }} className="space-y-3">
        <p className="text-xs text-gray-500">
          Fills the tiers you enter across all {tableCount} tables. Leave a tier blank to keep each
          table's current value.
        </p>
        {[0, 1, 2].map((i) => (
          <div key={i} className="flex items-center gap-2">
            <span className="w-24 shrink-0 text-sm text-gray-400 truncate">{labels[i] ?? DEFAULT_LABELS[i]}</span>
            <input
              className="input flex-1"
              type="number"
              min="0"
              placeholder="Keep current"
              value={values[i]}
              onChange={(e) => setValues(values.map((x, j) => (j === i ? e.target.value : x)))}
            />
          </div>
        ))}
        {save.isError && <p className="text-sm text-red-400">{save.error.message}</p>}
        <div className="flex gap-2 pt-1">
          <button type="button" className="btn-secondary flex-1" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn-primary flex-1" disabled={save.isPending || nothingFilled}>
            <Check className="h-4 w-4" />{save.isPending ? 'Applying…' : 'Apply to all'}
          </button>
        </div>
      </form>
    </Modal>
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
