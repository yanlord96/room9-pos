import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { reportsApi } from '@/lib/api'
import { businessNow } from '@/lib/utils'
import { X, Mail, Lock, Send, Eye } from 'lucide-react'

// The last finished business day (06:00–06:00).
function yesterday(): string {
  const d = businessNow()
  d.setDate(d.getDate() - 1)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

// Owner-only: preview the daily report email and send it now (to test the setup).
// The automatic send runs on the server every morning; this doesn't change it.
export default function DailyEmailModal({ onClose }: { onClose: () => void }) {
  const [password, setPassword] = useState('')
  const [date, setDate] = useState(yesterday())
  const [error, setError] = useState('')
  const [sentTo, setSentTo] = useState<string[] | null>(null)

  const preview = useMutation({
    mutationFn: () => reportsApi.dailyEmailPreview(password, date),
    onError: (e: Error) => setError(e.message),
  })
  const send = useMutation({
    mutationFn: () => reportsApi.dailyEmailSend(password, date),
    onSuccess: (r) => setSentTo(r.sent_to),
    onError: (e: Error) => setError(e.message),
  })

  const go = (action: 'preview' | 'send') => {
    setError('')
    setSentTo(null)
    if (!password) return setError('Isi password owner')
    action === 'preview' ? preview.mutate() : send.mutate()
  }

  const info = preview.data
  const busy = preview.isPending || send.isPending

  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm sm:p-4">
      <div className="card w-full sm:max-w-2xl p-5 sm:p-6 space-y-4 max-h-[92vh] overflow-y-auto rounded-2xl rounded-b-none sm:rounded-b-2xl">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="flex items-center gap-2 text-base font-semibold text-white"><Mail className="h-4 w-4 text-brand-400" /> Laporan harian via email</h2>
            <p className="text-sm text-gray-500">Dikirim otomatis tiap pagi untuk transaksi kemarin</p>
          </div>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label className="label flex items-center gap-1"><Lock className="h-3 w-3" /> Password owner</label>
            <input className="input w-full" type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <div>
            <label className="label">Tanggal laporan</label>
            <input className="input w-full" type="date" value={date} max={yesterday()} onChange={(e) => setDate(e.target.value)} />
          </div>
        </div>

        {info && (
          <div className="rounded-lg bg-gray-800/50 p-3 text-sm space-y-1">
            {info.missing ? (
              <p className="text-yellow-400">Email otomatis belum aktif — isi variabel {info.missing} di server.</p>
            ) : (
              <p className="text-gray-300">Otomatis tiap hari jam {String(info.hour).padStart(2, '0')}:00 WIB ke: <span className="text-white">{info.recipients?.join(', ')}</span></p>
            )}
            <p className="text-gray-500">Subjek: <span className="text-gray-300">{info.subject}</span></p>
          </div>
        )}
        {info && (
          <iframe title="Preview email" srcDoc={info.html} className="w-full h-[420px] rounded-lg bg-white" sandbox="" />
        )}

        {sentTo && <p className="text-sm text-green-400">Terkirim ke {sentTo.join(', ')}.</p>}
        {error && <p className="text-sm text-red-400">{error}</p>}

        <div className="flex gap-2">
          <button className="btn-secondary flex-1" onClick={() => go('preview')} disabled={busy}>
            <Eye className="h-4 w-4" /> {preview.isPending ? 'Memuat…' : 'Lihat'}
          </button>
          <button className="btn-primary flex-1" onClick={() => go('send')} disabled={busy}>
            <Send className="h-4 w-4" /> {send.isPending ? 'Mengirim…' : 'Kirim sekarang'}
          </button>
        </div>
      </div>
    </div>
  )
}
