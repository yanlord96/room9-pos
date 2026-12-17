import { useState, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { authApi } from '@/lib/api'
import { Eye, EyeOff } from 'lucide-react'

export default function LoginPage() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [showPw, setShowPw] = useState(false)

  const cached = qc.getQueryData(['me'])
  useEffect(() => {
    if (cached) navigate('/dashboard', { replace: true })
  }, [cached, navigate])

  const login = useMutation({
    mutationFn: () => authApi.login(username, password),
    onSuccess: (data) => {
      qc.setQueryData(['me'], data.user)
      navigate('/dashboard', { replace: true })
    },
  })

  return (
    <div className="flex min-h-screen items-center justify-center bg-slate-950 px-4">
      <div className="w-full max-w-sm">
        {/* Neon sign logo: double ring with a 9, "ROOM 9" and an underline */}
        <div className="mb-8 flex flex-col items-center gap-3">
          <svg
            viewBox="0 0 32 32"
            className="h-20 w-20 drop-shadow-[0_0_10px_rgba(56,189,248,0.55)]"
            aria-hidden="true"
          >
            <circle cx="16" cy="16" r="14" fill="none" stroke="#0c4a6e" strokeWidth="0.8" />
            <circle cx="16" cy="16" r="10.5" fill="none" stroke="#38bdf8" strokeWidth="1.8" />
            <text x="16" y="21" textAnchor="middle" fontFamily="Arial, Helvetica, sans-serif" fontSize="13" fontWeight="700" fill="#38bdf8">9</text>
          </svg>
          <h1 className="text-3xl font-semibold tracking-[0.3em] pl-[0.3em] text-sky-400 [text-shadow:0_0_12px_rgba(56,189,248,0.6)]">
            ROOM 9
          </h1>
          <div className="h-0.5 w-12 rounded-full bg-sky-500 shadow-[0_0_8px_rgba(14,165,233,0.8)]" />
        </div>

        {/* Form, outlined like a lit sign */}
        <form
          onSubmit={(e) => { e.preventDefault(); login.mutate() }}
          className="rounded-xl border border-sky-400/70 bg-slate-900/80 p-6 space-y-4 shadow-[0_0_24px_rgba(56,189,248,0.18)]"
        >
          <div>
            <label className="label" htmlFor="username">Username</label>
            <input
              id="username"
              className="input"
              type="text"
              autoComplete="username"
              autoFocus
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="admin"
            />
          </div>
          <div>
            <label className="label" htmlFor="password">Password</label>
            <div className="relative">
              <input
                id="password"
                className="input pr-10"
                type={showPw ? 'text' : 'password'}
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••"
              />
              <button
                type="button"
                onClick={() => setShowPw(!showPw)}
                className="absolute right-3 top-1/2 -translate-y-1/2 text-gray-500 hover:text-gray-300"
                tabIndex={-1}
              >
                {showPw ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </button>
            </div>
          </div>

          {login.isError && (
            <p className="text-sm text-red-400">{login.error.message}</p>
          )}

          <button
            type="submit"
            className="btn-primary w-full py-2.5"
            disabled={login.isPending || !username || !password}
          >
            {login.isPending ? 'Signing in…' : 'Sign in'}
          </button>
        </form>
      </div>
    </div>
  )
}
