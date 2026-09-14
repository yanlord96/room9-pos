import { Outlet } from 'react-router-dom'
import { useState } from 'react'
import { Menu, Circle } from 'lucide-react'
import Sidebar from './Sidebar'

export default function AppShell() {
  const [open, setOpen] = useState(false)

  return (
    <div className="flex h-screen overflow-hidden">
      {/* Desktop: persistent sidebar */}
      <div className="hidden lg:flex">
        <Sidebar />
      </div>

      {/* Mobile: off-canvas drawer */}
      {open && (
        <div className="fixed inset-0 z-50 lg:hidden">
          <div className="absolute inset-0 bg-black/60 backdrop-blur-sm" onClick={() => setOpen(false)} />
          <div className="absolute inset-y-0 left-0">
            <Sidebar onNavigate={() => setOpen(false)} />
          </div>
        </div>
      )}

      <div className="flex flex-1 flex-col overflow-hidden">
        {/* Mobile top bar with hamburger */}
        <header className="flex items-center gap-3 border-b border-gray-800 bg-gray-900 px-4 py-3 lg:hidden print:hidden">
          <button onClick={() => setOpen(true)} className="text-gray-300 hover:text-white" aria-label="Open menu">
            <Menu className="h-6 w-6" />
          </button>
          <div className="flex items-center gap-2">
            <div className="flex h-6 w-6 items-center justify-center rounded-md bg-brand-600">
              <Circle className="h-3 w-3 text-white fill-white" />
            </div>
            <span className="text-sm font-bold text-white">Room 9</span>
          </div>
        </header>

        <main className="flex-1 overflow-y-auto bg-gray-950">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
