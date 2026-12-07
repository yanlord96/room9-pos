import { useEffect, useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { waitlistApi, type WaitlistEntry, type PoolTable, type Customer } from '@/lib/api'
import { parseDate } from '@/lib/utils'
import { Users, Plus, X, Bell, MessageCircle, Armchair, StickyNote } from 'lucide-react'

// wa.me needs the number in international form without "+", spaces or the leading 0:
// "0812-3456-7221" / "+62 812 3456 7221" → "6281234567221".
export function waLink(phone: string): string {
  let digits = phone.replace(/\D/g, '')
  if (digits.startsWith('0')) digits = '62' + digits.slice(1)
  else if (digits.startsWith('8')) digits = '62' + digits
  return `https://wa.me/${digits}`
}

function waitedMinutes(createdAt: string, now: number): number {
  return Math.max(0, Math.floor((now - parseDate(createdAt).getTime()) / 60000))
}

function formatWait(min: number): string {
  if (min < 60) return `${min} min`
  return `${Math.floor(min / 60)}j ${min % 60}m`
}

export default function WaitingList({ tables, freeTables, customers, priceLabels, onSeat }: {
  tables: PoolTable[]
  freeTables: PoolTable[]
  customers: Customer[]
  priceLabels: string[]
  onSeat: (entry: WaitlistEntry, table: PoolTable) => void
}) {
  const qc = useQueryClient()
  const [picking, setPicking] = useState<WaitlistEntry | null>(null)
  const [now, setNow] = useState(Date.now())

  // Refresh the wait times every 30 seconds.
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(t)
  }, [])

  const { data } = useQuery({
    queryKey: ['waitlist'],
    queryFn: waitlistApi.list,
    staleTime: 0,
    refetchInterval: 10_000,
  })
  const entries = data?.entries ?? []

  const remove = useMutation({
    mutationFn: (id: number) => waitlistApi.remove(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['waitlist'] }),
  })

  const prefLabel = (e: WaitlistEntry) =>
    e.pref_table_id ? e.pref_table_name || 'Meja dihapus'
      : e.pref_tier ? priceLabels[e.pref_tier - 1] ?? `Harga ${e.pref_tier}`
      : 'Any'

  // Seat: go straight to the preferred table if it's free, or the only free table;
  // otherwise let staff pick which free table.
  const seat = (e: WaitlistEntry) => {
    const preferred = freeTables.find((t) => t.id === e.pref_table_id)
    if (preferred) return onSeat(e, preferred)
    if (freeTables.length === 1) return onSeat(e, freeTables[0])
    setPicking(e)
  }

  const next = entries[0]

  return (
    <div className="card overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3">
        <h2 className="flex items-center gap-2 text-sm font-medium text-gray-200">
          <Users className="h-4 w-4 text-gray-400" />
          Waiting list <span className="text-gray-500">· {entries.length}</span>
        </h2>
        {next && freeTables.length > 0 && (
          <div className="flex items-center gap-1.5 rounded-lg bg-green-900/30 px-3 py-1.5 text-xs text-green-400">
            <Bell className="h-3.5 w-3.5" />
            {freeTables.length <= 2
              ? `${freeTables.map((t) => t.name).join(' and ')} ${freeTables.length === 1 ? 'is' : 'are'} free`
              : `${freeTables.length} tables free`} — seat {next.name} next
          </div>
        )}
      </div>

      <AddForm tables={tables} customers={customers} priceLabels={priceLabels} />

      {entries.length === 0 ? (
        <p className="border-t border-gray-800 px-4 py-6 text-center text-sm text-gray-600">Belum ada yang menunggu</p>
      ) : (
        <div>
          <div className="hidden sm:grid grid-cols-[28px_minmax(0,1.4fr)_minmax(0,1.1fr)_56px_minmax(0,0.9fr)_72px_150px] gap-3 border-t border-gray-800 px-4 py-2 text-[11px] uppercase tracking-wide text-gray-500">
            <span>#</span><span>Customer</span><span>Phone</span><span>Orang</span><span>Mau meja</span><span>Tunggu</span><span />
          </div>
          {entries.map((e, i) => {
            const min = waitedMinutes(e.created_at, now)
            return (
              <div
                key={e.id}
                className="flex flex-col gap-2 border-t border-gray-800 px-4 py-3 text-sm sm:grid sm:grid-cols-[28px_minmax(0,1.4fr)_minmax(0,1.1fr)_56px_minmax(0,0.9fr)_72px_150px] sm:items-center sm:gap-3"
              >
                <div className="flex items-center gap-2 sm:contents">
                  <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-gray-800 text-xs font-medium text-gray-300">{i + 1}</span>
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium text-white">{e.name}</p>
                    {e.note && <p className="truncate text-xs italic text-gray-500">"{e.note}"</p>}
                  </div>
                  <span className={`sm:hidden shrink-0 rounded-full px-2 py-0.5 text-xs font-medium ${min >= 15 ? 'bg-yellow-900/40 text-yellow-400' : 'bg-gray-800 text-gray-400'}`}>{formatWait(min)}</span>
                </div>
                <span className="text-xs text-gray-400 sm:text-sm">
                  {e.phone}
                  <span className="sm:hidden"> · {e.party_size > 0 ? `${e.party_size} orang · ` : ''}{prefLabel(e)}</span>
                </span>
                <span className="hidden sm:block text-gray-300">{e.party_size > 0 ? e.party_size : '—'}</span>
                <span className="hidden sm:block truncate text-gray-300">{prefLabel(e)}</span>
                <span className="hidden sm:block">
                  <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${min >= 15 ? 'bg-yellow-900/40 text-yellow-400' : 'bg-gray-800 text-gray-400'}`}>{formatWait(min)}</span>
                </span>
                <div className="flex gap-1.5 sm:justify-end">
                  <button
                    onClick={() => seat(e)}
                    className={`${i === 0 ? 'btn-primary' : 'btn-secondary'} btn-sm flex-1 sm:flex-none`}
                  >
                    <Armchair className="h-3.5 w-3.5" /> Seat
                  </button>
                  <a
                    href={waLink(e.phone)}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="btn-secondary btn-sm"
                    title={`WhatsApp ${e.phone}`}
                    aria-label={`WhatsApp ${e.name}`}
                  >
                    <MessageCircle className="h-3.5 w-3.5 text-green-400" />
                  </a>
                  <button
                    onClick={() => remove.mutate(e.id)}
                    disabled={remove.isPending}
                    className="btn-ghost btn-sm text-gray-500 hover:text-red-400"
                    title="Hapus dari antrian"
                    aria-label={`Hapus ${e.name} dari antrian`}
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      )}

      {picking && (
        <TablePicker
          entry={picking}
          freeTables={freeTables}
          onPick={(t) => { const e = picking; setPicking(null); onSeat(e, t) }}
          onClose={() => setPicking(null)}
        />
      )}
    </div>
  )
}

function AddForm({ tables, customers, priceLabels }: { tables: PoolTable[]; customers: Customer[]; priceLabels: string[] }) {
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [phone, setPhone] = useState('')
  const [customerId, setCustomerId] = useState<number | null>(null)
  const [pref, setPref] = useState('') // '' = any, 't:<tableId>', 'p:<tier>'
  const [party, setParty] = useState('')
  const [note, setNote] = useState('')
  const [showNote, setShowNote] = useState(false)
  const [showSuggest, setShowSuggest] = useState(false)
  const [error, setError] = useState('')

  const suggestions = useMemo(() => {
    const q = name.trim().toLowerCase()
    if (q.length < 2 || customerId) return []
    return customers.filter((c) => c.name.toLowerCase().includes(q) || c.phone.includes(q)).slice(0, 6)
  }, [name, customers, customerId])

  const add = useMutation({
    mutationFn: () =>
      waitlistApi.add({
        name: name.trim(),
        phone: phone.trim(),
        customer_id: customerId ?? undefined,
        party_size: Number(party) || 0,
        pref_table_id: pref.startsWith('t:') ? Number(pref.slice(2)) : undefined,
        pref_tier: pref.startsWith('p:') ? Number(pref.slice(2)) : undefined,
        note: note.trim(),
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['waitlist'] })
      setName(''); setPhone(''); setCustomerId(null); setPref(''); setParty(''); setNote(''); setShowNote(false); setError('')
    },
    onError: (e: Error) => setError(e.message),
  })

  const submit = (ev: React.FormEvent) => {
    ev.preventDefault()
    if (!name.trim() || !phone.trim()) {
      setError('Isi nama dan nomor HP')
      return
    }
    add.mutate()
  }

  return (
    <form onSubmit={submit} className="space-y-2 px-4 pb-3">
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1.1fr)_minmax(0,1fr)_80px_auto]">
        <div className="relative col-span-2 sm:col-span-1">
          <input
            className="input w-full"
            placeholder="Nama / cari customer"
            value={name}
            onChange={(e) => { setName(e.target.value); setCustomerId(null); setShowSuggest(true); setError('') }}
            onFocus={() => setShowSuggest(true)}
            onBlur={() => setTimeout(() => setShowSuggest(false), 150)}
          />
          {showSuggest && suggestions.length > 0 && (
            <div className="absolute left-0 right-0 top-full z-20 mt-1 overflow-hidden rounded-lg border border-gray-700 bg-gray-900 shadow-lg">
              {suggestions.map((c) => (
                <button
                  key={c.id}
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => { setName(c.name); setPhone(c.phone); setCustomerId(c.id); setShowSuggest(false) }}
                  className="flex w-full items-center justify-between px-3 py-2 text-left text-sm hover:bg-gray-800"
                >
                  <span className="text-gray-200">{c.name}</span>
                  <span className="text-xs text-gray-500">{c.phone}</span>
                </button>
              ))}
            </div>
          )}
        </div>
        <input
          className="input w-full"
          placeholder="0812…"
          inputMode="tel"
          value={phone}
          onChange={(e) => { setPhone(e.target.value); setCustomerId(null); setError('') }}
        />
        <select className="input w-full" value={pref} onChange={(e) => setPref(e.target.value)}>
          <option value="">Any table</option>
          <optgroup label="Harga">
            {priceLabels.map((l, i) => <option key={i} value={`p:${i + 1}`}>{l}</option>)}
          </optgroup>
          <optgroup label="Meja">
            {tables.map((t) => <option key={t.id} value={`t:${t.id}`}>{t.name}</option>)}
          </optgroup>
        </select>
        <input
          className="input w-full"
          type="number"
          min="1"
          placeholder="Orang"
          value={party}
          onChange={(e) => setParty(e.target.value)}
        />
        <button type="submit" className="btn-secondary" disabled={add.isPending}>
          <Plus className="h-4 w-4" /> Add
        </button>
      </div>
      {showNote ? (
        <input className="input w-full" placeholder="Catatan, misal: dekat AC" value={note} onChange={(e) => setNote(e.target.value)} autoFocus />
      ) : (
        <button type="button" onClick={() => setShowNote(true)} className="flex items-center gap-1 text-xs text-gray-500 hover:text-gray-300">
          <StickyNote className="h-3 w-3" /> + note
        </button>
      )}
      {error && <p className="text-xs text-red-400">{error}</p>}
    </form>
  )
}

function TablePicker({ entry, freeTables, onPick, onClose }: {
  entry: WaitlistEntry
  freeTables: PoolTable[]
  onPick: (t: PoolTable) => void
  onClose: () => void
}) {
  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm sm:p-4">
      <div className="card w-full sm:max-w-sm p-5 space-y-4 rounded-2xl rounded-b-none sm:rounded-b-2xl">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-semibold text-white">Pilih meja</h2>
            <p className="text-sm text-gray-500">untuk {entry.name}</p>
          </div>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>
        {freeTables.length === 0 ? (
          <p className="text-sm text-gray-400">Belum ada meja kosong. Tunggu sampai ada sesi yang selesai.</p>
        ) : (
          <div className="grid grid-cols-2 gap-2">
            {freeTables.map((t) => (
              <button key={t.id} onClick={() => onPick(t)} className="btn-secondary justify-center">
                {t.name}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
