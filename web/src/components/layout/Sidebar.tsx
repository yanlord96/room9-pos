import { NavLink, useNavigate } from 'react-router-dom'
import {
  LayoutDashboard, Users, UtensilsCrossed,
  Table2, BarChart3, LogOut, CreditCard, ShieldCheck, Wallet, ShoppingBag, TrendingUp, Target, Package,
} from 'lucide-react'
import { useAuth } from '@/hooks/useAuth'
import { useQueryClient, useMutation } from '@tanstack/react-query'
import { authApi } from '@/lib/api'
import { cn } from '@/lib/utils'
import NeonLogo from '@/components/NeonLogo'

const nav = [
  { to: '/dashboard', label: 'Dashboard', icon: LayoutDashboard },
  { to: '/walk-in', label: 'Walk-in Order', icon: ShoppingBag },
  { to: '/customers', label: 'Customers', icon: Users },
  { to: '/menu', label: 'Menu', icon: UtensilsCrossed },
  { to: '/retail', label: 'Retail', icon: Package },
  { to: '/tables', label: 'Tables', icon: Table2 },
  // TV Display (/display) is hidden from the menu since it's rarely used; the page
  // still works at its address for a screen that has it bookmarked.
]

const adminNav = [
  { to: '/payments', label: 'Payments', icon: CreditCard },
  { to: '/expenses', label: 'Expenses', icon: Wallet },
  { to: '/reports', label: 'Reports', icon: BarChart3 },
  { to: '/analytics', label: 'Analytics', icon: TrendingUp },
  { to: '/targets', label: 'Target', icon: Target },
  { to: '/users', label: 'Users', icon: ShieldCheck },
]

export default function Sidebar({ onNavigate }: { onNavigate?: () => void }) {
  const { user, isAdmin } = useAuth()
  const qc = useQueryClient()
  const navigate = useNavigate()

  const logout = useMutation({
    mutationFn: authApi.logout,
    onSuccess: () => {
      qc.setQueryData(['me'], null)
      navigate('/login', { replace: true })
    },
  })

  return (
    <aside className="flex h-screen w-56 flex-col bg-[#020815] border-r border-sky-500/40 shadow-[0_0_20px_rgba(56,189,248,0.08)] print:hidden">
      {/* Logo */}
      <div className="flex flex-col items-center gap-1.5 px-5 py-5 border-b border-sky-500/30">
        <NeonLogo className="h-11 w-11" />
        <p className="text-sm font-semibold tracking-[0.3em] pl-[0.3em] text-sky-400 [text-shadow:0_0_10px_rgba(56,189,248,0.6)]">ROOM 9</p>
      </div>

      {/* Nav */}
      <nav className="flex-1 overflow-y-auto px-3 py-4 space-y-0.5">
        {nav.map(({ to, label, icon: Icon }) => (
          <NavLink
            key={to}
            to={to}
            onClick={onNavigate}
            className={({ isActive }) =>
              cn(
                'flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm transition-colors',
                isActive
                  ? 'border border-sky-400 bg-sky-500/10 text-sky-300 font-medium shadow-[0_0_12px_rgba(56,189,248,0.3)]'
                  : 'border border-transparent text-gray-400 hover:bg-sky-500/5 hover:text-gray-100',
              )
            }
          >
            <Icon className="h-4 w-4 shrink-0" />
            {label}
          </NavLink>
        ))}

        {isAdmin && (
          <>
            <div className="my-2 border-t border-sky-500/20" />
            {adminNav.map(({ to, label, icon: Icon }) => (
              <NavLink
                key={to}
                to={to}
                onClick={onNavigate}
                className={({ isActive }) =>
                  cn(
                    'flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm transition-colors',
                    isActive
                      ? 'border border-sky-400 bg-sky-500/10 text-sky-300 font-medium shadow-[0_0_12px_rgba(56,189,248,0.3)]'
                      : 'border border-transparent text-gray-400 hover:bg-sky-500/5 hover:text-gray-100',
                  )
                }
              >
                <Icon className="h-4 w-4 shrink-0" />
                {label}
              </NavLink>
            ))}
          </>
        )}
      </nav>

      {/* User */}
      <div className="border-t border-sky-500/30 px-3 py-3">
        <div className="flex items-center gap-3 rounded-lg px-3 py-2.5">
          <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full border border-sky-400 text-xs font-bold text-sky-300 uppercase shadow-[0_0_8px_rgba(56,189,248,0.35)]">
            {user?.name?.[0] ?? '?'}
          </div>
          <div className="min-w-0 flex-1">
            <p className="truncate text-xs font-medium text-gray-200">{user?.name}</p>
            <p className="text-xs text-gray-500 capitalize">{user?.role}</p>
          </div>
          <button
            onClick={() => logout.mutate()}
            disabled={logout.isPending}
            className="text-gray-500 hover:text-red-400 transition-colors"
            title="Logout"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </div>
    </aside>
  )
}
