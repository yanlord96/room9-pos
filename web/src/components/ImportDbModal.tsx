import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { importApi, type ImportResult } from '@/lib/api'
import { X, Upload, Lock, Download } from 'lucide-react'

// Owner-only: merge a database file from another Room 9 server (e.g. Biznet after an
// outage) into this one. Always previews first; the real import backs up this
// database before changing anything, and re-importing the same file adds nothing.
export default function ImportDbModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const [file, setFile] = useState<File | null>(null)
  const [password, setPassword] = useState('')
  const [preview, setPreview] = useState<ImportResult | null>(null)
  const [done, setDone] = useState<ImportResult | null>(null)
  const [error, setError] = useState('')

  const run = useMutation({
    mutationFn: (dryRun: boolean) => importApi.run(file!, password, dryRun),
    onSuccess: (r) => {
      if (r.dry_run) return setPreview(r)
      setDone(r)
      qc.invalidateQueries()
    },
    onError: (e: Error) => setError(e.message),
  })

  const download = useMutation({
    mutationFn: () => importApi.download(password),
    onError: (e: Error) => setError(e.message),
  })

  const start = (dryRun: boolean) => {
    setError('')
    if (!file) return setError('Pilih file database')
    if (!password) return setError('Isi password owner')
    run.mutate(dryRun)
  }

  const result = done ?? preview
  const nothingNew = result && result.sessions + result.walkin_orders + result.expenses + result.customers + result.menu_items === 0

  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-sm sm:p-4">
      <div className="card w-full sm:max-w-md p-5 sm:p-6 space-y-4 max-h-[92vh] overflow-y-auto rounded-2xl rounded-b-none sm:rounded-b-2xl">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="flex items-center gap-2 text-base font-semibold text-white"><Upload className="h-4 w-4 text-brand-400" /> Import database</h2>
            <p className="text-sm text-gray-500">Gabungkan data dari server lain (mis. Biznet)</p>
          </div>
          <button onClick={onClose} className="btn-ghost p-1.5 rounded-lg"><X className="h-4 w-4" /></button>
        </div>

        {!done && (
          <>
            <div>
              <label className="label">File database (.db atau .zip dari email)</label>
              <input
                type="file"
                accept=".db,.sqlite,.zip,application/octet-stream,application/zip"
                className="block w-full text-sm text-gray-400 file:mr-3 file:rounded-lg file:border-0 file:bg-gray-800 file:px-3 file:py-2 file:text-gray-200"
                onChange={(e) => { setFile(e.target.files?.[0] ?? null); setPreview(null); setError('') }}
              />
            </div>
            <div>
              <label className="label flex items-center gap-1"><Lock className="h-3 w-3" /> Password owner</label>
              <input className="input w-full" type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
            </div>
          </>
        )}

        {result && (
          <div className="rounded-lg bg-gray-800/50 p-3 text-sm space-y-1.5">
            <p className="font-medium text-white">{done ? 'Import selesai' : 'Yang akan ditambahkan'}</p>
            {nothingNew ? (
              <p className="text-gray-400">Tidak ada data baru — file ini sudah pernah diimport.</p>
            ) : (
              <ul className="text-gray-300 space-y-0.5">
                <li>{result.sessions} transaksi meja ({result.orders} pesanan F&B)</li>
                <li>{result.walkin_orders} transaksi walk-in</li>
                <li>{result.expenses} pengeluaran</li>
                <li>{result.customers} customer baru</li>
                {result.menu_items > 0 && <li>{result.menu_items} menu baru: {result.menu_item_names.join(', ')}</li>}
                {result.tables > 0 && <li>{result.tables} meja baru</li>}
                {result.users > 0 && <li>{result.users} user baru</li>}
              </ul>
            )}
            {result.already_imported > 0 && <p className="text-xs text-gray-500">{result.already_imported} data sudah ada sebelumnya, dilewati.</p>}
            {result.skipped_active.length > 0 && (
              <div className="text-xs text-yellow-400">
                <p>Sesi yang masih berjalan di file tidak diimport:</p>
                <ul className="list-disc pl-4">
                  {result.skipped_active.map((s, i) => (
                    <li key={i}>{s.table} · {s.customer} · mulai {new Date(s.started_at).toLocaleString('id-ID', { dateStyle: 'short', timeStyle: 'short' })}</li>
                  ))}
                </ul>
              </div>
            )}
            {done?.backup && <p className="text-xs text-gray-500">Backup sebelum import: {done.backup}</p>}
          </div>
        )}

        {error && <p className="text-sm text-red-400">{error}</p>}

        {!done && (
          <button
            type="button"
            className="flex items-center gap-1.5 text-xs text-gray-400 hover:text-gray-200 disabled:opacity-50"
            disabled={download.isPending}
            onClick={() => { setError(''); if (!password) return setError('Isi password owner'); download.mutate() }}
          >
            <Download className="h-3.5 w-3.5" /> {download.isPending ? 'Menyiapkan…' : 'Download database server ini'}
          </button>
        )}

        <div className="flex gap-2">
          {done ? (
            <button className="btn-primary flex-1" onClick={onClose}>Selesai</button>
          ) : (
            <>
              <button className="btn-secondary flex-1" onClick={() => start(true)} disabled={run.isPending}>
                {run.isPending && run.variables ? 'Mengecek…' : 'Cek dulu'}
              </button>
              <button className="btn-primary flex-1" onClick={() => start(false)} disabled={run.isPending || !preview || !!nothingNew}>
                {run.isPending && run.variables === false ? 'Mengimport…' : 'Import'}
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
