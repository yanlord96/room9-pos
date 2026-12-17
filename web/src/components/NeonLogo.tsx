// The Room 9 neon sign mark: a glowing double ring with a 9 (same as the tab icon).
export default function NeonLogo({ className = 'h-8 w-8', ring = true }: { className?: string; ring?: boolean }) {
  return (
    <svg viewBox="0 0 32 32" className={`${className} drop-shadow-[0_0_6px_rgba(56,189,248,0.55)]`} aria-hidden="true">
      {ring && <circle cx="16" cy="16" r="14" fill="none" stroke="#0c4a6e" strokeWidth="0.8" />}
      <circle cx="16" cy="16" r="10.5" fill="none" stroke="#38bdf8" strokeWidth="1.8" />
      <text x="16" y="21" textAnchor="middle" fontFamily="Arial, Helvetica, sans-serif" fontSize="13" fontWeight="700" fill="#38bdf8">9</text>
    </svg>
  )
}
