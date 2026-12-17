import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { targetsApi, type TargetTier, type TargetData } from '@/lib/api'
import { formatRp, MONTH_NAMES, businessNow } from '@/lib/utils'
import { Target as TargetIcon, Table2, UtensilsCrossed, Gift, CheckCircle2, Lock, Pencil, X, Eye, EyeOff } from 'lucide-react'

const MASK = '••••••'

export default function TargetsPage() {
  const now = businessNow() // month pickers follow the 06:00 business day
  const [year, setYear] = useState(now.getFullYear())
  const [month, setMonth] = useState(now.getMonth() + 1)
  const [editing, setEditing] = useState(false)
  // Hide mode: masks goals and raw figures (shows % progress only) so the page can be
  // screenshotted for workers without revealing the targets or shop revenue.
  const [hidden, setHidden] = useState(false)

  const { data, isLoading } = useQuery({
    queryKey: ['targets', year, month],
    queryFn: () => targetsApi.get(year, month),
  })

  const yearOptions = Array.from({ length: 5 }, (_, i) => now.getFullYear() - i)

  return (
    <div className="p-6 space-y-5">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-white">Target</h1>
          <p className="text-sm text-gray-500">Target bulanan & bonus pekerja</p>
        </div>
        <div className="flex items-center gap-2">
          <button
            onClick={() => setHidden((v) => !v)}
            className={`p-2 rounded-lg transition-colors ${hidden ? 'bg-brand-600/20 text-brand-400 hover:bg-brand-600/30' : 'btn-ghost text-gray-400 hover:text-white'}`}
            title={hidden ? 'Tampilkan angka target' : 'Sembunyikan angka target'}
          >
            {hidden ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
          </button>
          {!hidden && (
            <button onClick={() => setEditing(true)} className="btn-secondary btn-sm" disabled={!data}>
              <Pencil className="h-4 w-4" /> Atur Target
            </button>
          )}
        </div>
      </div>

      <div className="card p-4 flex flex-wrap gap-3">
        <div>
          <label className="label">Month</label>
          <select className="input w-36" value={month} onChange={(e) => setMonth(Number(e.target.value))}>
            {MONTH_NAMES.map((m, i) => <option key={i} value={i + 1}>{m}</option>)}
          </select>
        </div>
        <div>
          <label className="label">Year</label>
          <select className="input w-28" value={year} onChange={(e) => setYear(Number(e.target.value))}>
            {yearOptions.map((y) => <option key={y} value={y}>{y}</option>)}
          </select>
        </div>
      </div>

      {isLoading || !data ? (
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
          {Array.from({ length: 3 }).map((_, i) => <div key={i} className="card h-24 animate-pulse" />)}
        </div>
      ) : (
        <>
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <StatCard icon={Table2} label="Revenue meja" value={hidden ? MASK : formatRp(data.table)} />
            <StatCard icon={UtensilsCrossed} label="Revenue F&B" value={hidden ? MASK : formatRp(data.fnb)} />
            {/* Retail is shown for information only; it doesn't count toward any target. */}
            <StatCard icon={Gift} label="Bonus per pekerja" value={formatRp(data.bonus_total)} highlight />
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
            {data.targets.map((t, i) => (
              <TierCard key={i} index={i} tier={t} data={data} hidden={hidden} />
            ))}
          </div>

          <p className="text-xs text-gray-500">
            Setiap target butuh revenue meja <em>dan</em> revenue F&B (meja + walk-in); target F&B 0 berarti hanya revenue meja yang dihitung.
            Penjualan Retail (aksesoris & barang{!hidden && data.retail > 0 ? `, bulan ini ${formatRp(data.retail)}` : ''}) tidak dihitung ke target.
            Bonus bertumpuk dan setiap target harus melewati target sebelumnya. Hanya sesi yang sudah selesai yang dihitung.
          </p>
        </>
      )}

      {editing && data && (
        <EditTargetsModal
          initial={data.targets}
          onClose={() => setEditing(false)}
        />
      )}
    </div>
  )
}

function TierCard({ index, tier, data, hidden }: { index: number; tier: TargetTier; data: TargetData; hidden: boolean }) {
  const achieved = data.achieved[index]
  const tablePct = Math.min(100, tier.table > 0 ? (data.table / tier.table) * 100 : 0)
  const fnbPct = Math.min(100, tier.fnb > 0 ? (data.fnb / tier.fnb) * 100 : 100)
  const cumulative = data.targets.slice(0, index + 1).reduce((s, t) => s + t.bonus, 0)

  return (
    <div className={`card p-4 space-y-4 ${achieved ? 'border-brand-600/60 bg-brand-600/5' : ''}`}>
      <div className="flex items-start justify-between">
        <div className="flex items-center gap-2">
          <TargetIcon className={`h-4 w-4 ${achieved ? 'text-brand-400' : 'text-gray-500'}`} />
          <h2 className="text-sm font-semibold text-white">Target {index + 1}</h2>
        </div>
        {achieved ? (
          <span className="flex items-center gap-1 text-xs font-medium text-brand-400">
            <CheckCircle2 className="h-3.5 w-3.5" /> Tercapai
          </span>
        ) : (
          <span className="text-xs text-gray-500">Belum tercapai</span>
        )}
      </div>

      <div>
        <p className="text-2xl font-bold text-white">+{formatRp(tier.bonus)}</p>
        <p className="text-xs text-gray-500">Total s/d target ini: {formatRp(cumulative)}</p>
      </div>

      <Progress label="Revenue meja" current={formatRp(data.table)} goal={formatRp(tier.table)} pct={tablePct} hidden={hidden} />
      {tier.fnb > 0 && (
        <Progress label="Revenue F&B" current={formatRp(data.fnb)} goal={formatRp(tier.fnb)} pct={fnbPct} hidden={hidden} />
      )}
    </div>
  )
}

function Progress({ label, current, goal, pct, hidden }: { label: string; current: string; goal: string; pct: number; hidden: boolean }) {
  return (
    <div className="space-y-1.5">
      <div className="flex justify-between text-xs">
        <span className="text-gray-400">{label}</span>
        <span className="text-gray-300">{hidden ? `${Math.floor(pct)}%` : `${current} / ${goal}`}</span>
      </div>
      <div className="h-2 rounded-full bg-gray-800 overflow-hidden">
        <div
          className={`h-full rounded-full ${pct >= 100 ? 'bg-brand-500' : 'bg-gray-500'}`}
          style={{ width: `${pct}%` }}
        />
      </div>
    </div>
  )
}

function StatCard({ icon: Icon, label, value, highlight }: { icon: typeof Table2; label: string; value: string; highlight?: boolean }) {
  return (
    <div className="card p-4">
      <p className="flex items-center gap-1.5 text-xs text-gray-500 mb-1"><Icon className="h-3.5 w-3.5" />{label}</p>
      <p className={`text-lg font-bold ${highlight ? 'text-brand-400' : 'text-white'}`}>{value}</p>
    </div>
  )
}

function EditTargetsModal({ initial, onClose }: { initial: TargetTier[]; onClose: () => void }) {
  const qc = useQueryClient()
  const [tiers, setTiers] = useState<TargetTier[]>(initial.map((t) => ({ ...t })))
  const [password, setPassword] = useState('')
  const [showPw, setShowPw] = useState(false)
  const [error, setError] = useState('')

  const save = useMutation({
    mutationFn: () => targetsApi.update(password, tiers),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['targets'] })
      onClose()
    },
    onError: (e: Error) => setError(e.message),
  })

  const set = (i: number, field: keyof TargetTier, value: string) => {
    setError('')
    setTiers((prev) => prev.map((t, j) => (j === i ? { ...t, [field]: Number(value) || 0 } : t)))
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-sm p-4">
      <div className="card w-full max-w-md p-6 space-y-4 max-h-[90vh] overflow-y-auto">
        <div className="flex items-center justify-between">
          <h2 className="text-base font-semibold text-white">Atur Target & Bonus</h2>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>

        {tiers.map((t, i) => (
          <div key={i} className="space-y-2 border-b border-gray-800 pb-4">
            <p className="text-sm font-medium text-gray-200">Target {i + 1}</p>
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label className="label">Revenue meja (Rp)</label>
                <input type="number" min={0} step={1000000} className="input w-full" value={t.table} onChange={(e) => set(i, 'table', e.target.value)} />
              </div>
              <div>
                <label className="label">Bonus (Rp)</label>
                <input type="number" min={0} step={1000} className="input w-full" value={t.bonus} onChange={(e) => set(i, 'bonus', e.target.value)} />
              </div>
              <div className="col-span-2">
                <label className="label">Revenue F&B (Rp) — isi 0 jika tidak ada target F&B</label>
                <input type="number" min={0} step={10000} className="input w-full" value={t.fnb} onChange={(e) => set(i, 'fnb', e.target.value)} />
              </div>
            </div>
          </div>
        ))}

        <div>
          <label className="label flex items-center gap-1.5"><Lock className="h-3.5 w-3.5" /> Password owner</label>
          <div className="relative">
            <input
              type={showPw ? 'text' : 'password'}
              className="input w-full pr-10"
              value={password}
              onChange={(e) => { setPassword(e.target.value); setError('') }}
              onKeyDown={(e) => e.key === 'Enter' && password && save.mutate()}
            />
            <button
              type="button"
              onClick={() => setShowPw((v) => !v)}
              className="absolute right-3 top-1/2 -translate-y-1/2 text-gray-500 hover:text-gray-300"
            >
              {showPw ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          </div>
        </div>

        {error && <p className="text-xs text-red-400">{error}</p>}

        <div className="flex gap-2">
          <button className="btn-secondary flex-1" onClick={onClose}>Batal</button>
          <button className="btn-primary flex-1" disabled={!password || save.isPending} onClick={() => save.mutate()}>
            {save.isPending ? 'Menyimpan…' : 'Simpan'}
          </button>
        </div>
      </div>
    </div>
  )
}
