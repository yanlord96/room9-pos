const BASE = '/api'

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...options?.headers },
    ...options,
  })

  if (res.status === 401 && path !== '/auth/login') {
    window.dispatchEvent(new CustomEvent('auth:expired'))
    throw new Error('Unauthorized')
  }

  if (!res.ok) {
    const body = await res.json().catch(() => ({}))
    throw new Error(body.error ?? `HTTP ${res.status}`)
  }

  if (res.status === 204) return undefined as T
  return res.json()
}

// ── Auth ─────────────────────────────────────────────────────────────────────
export const authApi = {
  login: (username: string, password: string) =>
    request<{ user: User }>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request<{ ok: boolean }>('/auth/logout', { method: 'POST' }),
  me: () => request<{ user: User }>('/auth/me'),
}

// ── Dashboard ─────────────────────────────────────────────────────────────────
export const dashboardApi = {
  get: () => request<DashboardData>('/dashboard'),
}

// ── Customers ─────────────────────────────────────────────────────────────────
export const customersApi = {
  list: (q?: string) => request<{ customers: Customer[] }>(`/customers${q ? `?q=${encodeURIComponent(q)}` : ''}`),
  create: (data: { name: string; phone: string }) =>
    request<Customer>('/customers', { method: 'POST', body: JSON.stringify(data) }),
  update: (id: number, data: { name: string; phone: string }) =>
    request<Customer>(`/customers/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  delete: (id: number) =>
    request<{ ok: boolean }>(`/customers/${id}`, { method: 'DELETE' }),
}

// ── Menu ──────────────────────────────────────────────────────────────────────
type ComboComponentInput = { component_id: number; quantity: number }

export const menuApi = {
  list: () => request<{ items: MenuItem[] }>('/menu'),
  create: (data: { name: string; category: string; price: number; stock: number; cost?: number; kind?: 'fnb' | 'retail'; components?: ComboComponentInput[] }) =>
    request<MenuItem>('/menu', { method: 'POST', body: JSON.stringify(data) }),
  update: (id: number, data: { name: string; category: string; price: number; is_available: boolean; stock: number; cost?: number; kind?: 'fnb' | 'retail'; components?: ComboComponentInput[] }) =>
    request<MenuItem>(`/menu/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  delete: (id: number) =>
    request<{ ok: boolean }>(`/menu/${id}`, { method: 'DELETE' }),
  // Move items between the Menu (F&B) and Retail sections (admin only).
  setKind: (ids: number[], kind: 'fnb' | 'retail') =>
    request<{ moved: number }>('/menu-kind', { method: 'PUT', body: JSON.stringify({ ids, kind }) }),
}

// ── Tables ────────────────────────────────────────────────────────────────────
type TablePrices = { price1: number; price2: number; price3: number }

export const tablesApi = {
  list: () => request<{ tables: PoolTable[] }>('/tables'),
  create: (data: { name: string } & TablePrices) =>
    request<PoolTable>('/tables', { method: 'POST', body: JSON.stringify(data) }),
  update: (id: number, data: { name: string; status?: string } & TablePrices) =>
    request<PoolTable>(`/tables/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  delete: (id: number) =>
    request<{ ok: boolean; archived?: boolean }>(`/tables/${id}`, { method: 'DELETE' }),
  // Sets one or more tiers across all tables at once; omit a tier to leave it unchanged.
  bulkPrice: (data: { price1?: number; price2?: number; price3?: number }) =>
    request<{ ok: boolean }>('/table-prices', { method: 'PUT', body: JSON.stringify(data) }),
}

// ── Settings ──────────────────────────────────────────────────────────────────
export const settingsApi = {
  get: () => request<{ price_labels: string[] }>('/settings'),
  update: (price_labels: string[]) =>
    request<{ price_labels: string[] }>('/settings', { method: 'PUT', body: JSON.stringify({ price_labels }) }),
}

// ── Bookings ──────────────────────────────────────────────────────────────────
export const bookingsApi = {
  page: () => request<BookingPageData>('/bookings'),
  // customer_id may be 0 when seating from the waiting list (waitlist_id); the server then books that entry's customer.
  start: (data: { table_id: number; customer_id: number; waitlist_id?: number; billing_type: 'open' | 'fixed'; duration_minutes: number; price_tier: number }) =>
    request<{ session_id: number }>('/bookings/start', {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  detail: (id: number) => request<SessionDetailData>(`/bookings/${id}`),
  end: (id: number, payment_method: string) =>
    request<{ session_id: number }>(`/bookings/${id}/end`, {
      method: 'POST',
      body: JSON.stringify({ payment_method }),
    }),
  receipt: (id: number) => request<ReceiptData>(`/bookings/${id}/receipt`),
  extend: (id: number, addMinutes: number) =>
    request<{ ok: boolean; duration_minutes: number }>(`/bookings/${id}/extend`, {
      method: 'POST',
      body: JSON.stringify({ add_minutes: addMinutes }),
    }),
  kitchen: (id: number) =>
    request<{ orders: Order[] }>(`/bookings/${id}/kitchen`, { method: 'POST' }),
  transfer: (id: number, tableId: number) =>
    request<{ ok: boolean }>(`/bookings/${id}/transfer`, {
      method: 'POST',
      body: JSON.stringify({ table_id: tableId }),
    }),
}

// ── Orders ────────────────────────────────────────────────────────────────────
export const ordersApi = {
  create: (data: { session_id: number; menu_item_id: number; quantity: number; note?: string }) =>
    request<Order>('/orders', { method: 'POST', body: JSON.stringify(data) }),
  delete: (id: number) =>
    request<{ ok: boolean; session_id: number }>(`/orders/${id}`, { method: 'DELETE' }),
}

// ── Users ─────────────────────────────────────────────────────────────────────
export const usersApi = {
  list: () => request<{ users: User[] }>('/users'),
  create: (data: { username: string; name: string; password: string; role: string }) =>
    request<User>('/users', { method: 'POST', body: JSON.stringify(data) }),
  update: (id: number, data: { name: string; role: string; password?: string }) =>
    request<User>(`/users/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  delete: (id: number) =>
    request<{ ok: boolean }>(`/users/${id}`, { method: 'DELETE' }),
}

// ── Payments ──────────────────────────────────────────────────────────────────
// ── Import (merge another Room 9 database file, e.g. the Biznet server's) ───────
export type ImportResult = {
  dry_run: boolean
  backup?: string
  users: number
  tables: number
  customers: number
  menu_items: number
  menu_item_names: string[]
  sessions: number
  orders: number
  walkin_orders: number
  expenses: number
  already_imported: number
  skipped_active: { table: string; customer: string; started_at: string }[]
}

export const importApi = {
  // Multipart upload, so it can't go through request() (which sends JSON).
  run: async (file: File, password: string, dryRun: boolean): Promise<ImportResult> => {
    const form = new FormData()
    form.append('file', file)
    form.append('password', password)
    form.append('dry_run', String(dryRun))
    const res = await fetch(`${BASE}/import`, { method: 'POST', credentials: 'include', body: form })
    const body = await res.json().catch(() => ({}))
    if (!res.ok) throw new Error(body.error ?? `HTTP ${res.status}`)
    return body
  },
  // Downloads a copy of this server's database (owner password).
  download: async (password: string) => {
    const form = new FormData()
    form.append('password', password)
    const res = await fetch(`${BASE}/export`, { method: 'POST', credentials: 'include', body: form })
    if (!res.ok) {
      const body = await res.json().catch(() => ({}))
      throw new Error(body.error ?? `HTTP ${res.status}`)
    }
    const name = res.headers.get('Content-Disposition')?.match(/filename="?([^"]+)"?/)?.[1] ?? 'room9.db'
    const url = URL.createObjectURL(await res.blob())
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    URL.revokeObjectURL(url)
  },
}

export const paymentsApi = {
  list: (year?: number, month?: number) => {
    const params = year && month
      ? `?year=${year}&month=${String(month).padStart(2, '0')}`
      : year ? `?year=${year}` : ''
    return request<{ payments: Payment[] }>(`/payments${params}`)
  },
  // Admin: enter a table transaction afterwards (e.g. from the notebook during an outage).
  manual: (data: ManualSessionInput) =>
    request<{ session_id: number; table_charge: number; fnb_charge: number }>('/bookings/manual', { method: 'POST', body: JSON.stringify(data) }),
  updateMethod: (type: 'table' | 'walkin', id: number, payment_method: string) =>
    request<{ ok: boolean; payment_method: string }>(`/payments/${type}/${id}/method`, { method: 'PUT', body: JSON.stringify({ payment_method }) }),
  deleteSession: (id: number, password: string) =>
    request<{ ok: boolean }>(`/payments/session/${id}`, { method: 'DELETE', body: JSON.stringify({ password }) }),
  deleteWalkin: (id: number, password: string) =>
    request<{ ok: boolean }>(`/payments/walkin/${id}`, { method: 'DELETE', body: JSON.stringify({ password }) }),
}

// ── Reports ───────────────────────────────────────────────────────────────────
export const reportsApi = {
  get: (params: { period: string; year: number; month: number; full?: boolean }) =>
    request<ReportData>(`/reports?period=${params.period}&year=${params.year}&month=${params.month}${params.full ? '&full=true' : ''}`),
  verify: (password: string) =>
    request<{ ok: boolean }>('/reports/verify', { method: 'POST', body: JSON.stringify({ password }) }),
  // Daily email report (owner password): preview the HTML, or send it now.
  dailyEmailPreview: (password: string, date: string) =>
    request<{ subject: string; html: string; recipients: string[] | null; missing: string; hour: number }>('/reports/daily-email/preview', { method: 'POST', body: JSON.stringify({ password, date }) }),
  dailyEmailSend: (password: string, date: string) =>
    request<{ sent_to: string[]; date: string }>('/reports/daily-email', { method: 'POST', body: JSON.stringify({ password, date }) }),
}

// ── Walk-in ───────────────────────────────────────────────────────────────────
export const walkinApi = {
  list: () => request<{ orders: WalkinOrder[] }>('/walk-in'),
  checkout: (data: { payment_method: string; note: string; items: { menu_item_id: number; quantity: number }[] }) =>
    request<{ order_id: number }>('/walk-in/checkout', { method: 'POST', body: JSON.stringify(data) }),
  receipt: (id: number) => request<{ order: WalkinOrder; items: WalkinOrderItem[] }>(`/walk-in/${id}/receipt`),
}

// ── Expenses ──────────────────────────────────────────────────────────────────
export const expensesApi = {
  list: (year?: number, month?: number) => {
    const params = year && month ? `?year=${year}&month=${String(month).padStart(2,'0')}` : year ? `?year=${year}` : ''
    return request<{ expenses: Expense[]; total: number }>(`/expenses${params}`)
  },
  create: (data: { amount: number; category: string; description: string; expense_date: string }) =>
    request<Expense>('/expenses', { method: 'POST', body: JSON.stringify(data) }),
  update: (id: number, data: { amount: number; category: string; description: string; expense_date: string }) =>
    request<{ ok: boolean }>(`/expenses/${id}`, { method: 'PUT', body: JSON.stringify(data) }),
  delete: (id: number) =>
    request<{ ok: boolean }>(`/expenses/${id}`, { method: 'DELETE' }),
}

// ── Charts ────────────────────────────────────────────────────────────────────
export const chartsApi = {
  get: (year: number, month: number) =>
    request<ChartData>(`/charts?year=${year}&month=${month}`),
}

// ── Analytics ─────────────────────────────────────────────────────────────────
export const analyticsApi = {
  get: (year: number, month: number) =>
    request<AnalyticsData>(`/analytics?year=${year}&month=${month}`),
}

// ── Targets ───────────────────────────────────────────────────────────────────
export const targetsApi = {
  get: (year: number, month: number) =>
    request<TargetData>(`/targets?year=${year}&month=${month}`),
  update: (password: string, targets: TargetTier[]) =>
    request<{ targets: TargetTier[] }>('/targets', { method: 'PUT', body: JSON.stringify({ password, targets }) }),
}

// ── Waiting list ──────────────────────────────────────────────────────────────
export const waitlistApi = {
  list: () => request<{ entries: WaitlistEntry[] }>('/waitlist'),
  add: (data: { name: string; phone: string; customer_id?: number; party_size?: number; pref_table_id?: number; pref_tier?: number; note?: string }) =>
    request<{ id: number }>('/waitlist', { method: 'POST', body: JSON.stringify(data) }),
  remove: (id: number) => request<{ ok: boolean }>(`/waitlist/${id}`, { method: 'DELETE' }),
}

// ── Types ─────────────────────────────────────────────────────────────────────
export type ManualSessionInput = {
  table_id: number
  customer_id?: number
  customer_name?: string
  customer_phone?: string
  price_tier: number
  billing_type: 'open' | 'fixed'
  duration_minutes: number
  started_at: string // ISO
  status: 'completed' | 'active'
  ended_at?: string // ISO, completed only
  table_charge?: number // completed only; omit to calculate
  payment_method?: string
  items: { menu_item_id: number; quantity: number }[]
}

export type WaitlistEntry = {
  id: number
  name: string
  phone: string
  customer_id: number | null
  party_size: number
  pref_table_id: number | null
  pref_table_name: string
  pref_tier: number | null // 1–3, price tier
  note: string
  created_at: string
}

export type TargetTier = { table: number; fnb: number; bonus: number } // table = table revenue goal (Rp)

export type TargetData = {
  year: number
  month: number
  targets: TargetTier[]
  table: number // table revenue this month
  fnb: number // food & drink only
  retail: number // not counted toward the targets
  achieved: boolean[]
  bonus_total: number
}

export type User = {
  id: number
  username: string
  name: string
  role: 'admin' | 'staff'
  created_at?: string
}

export type Customer = {
  id: number
  name: string
  phone: string
}

export type MenuComponent = {
  component_id: number
  name: string
  quantity: number
}

export type MenuItem = {
  id: number
  name: string
  category: string
  kind?: 'fnb' | 'retail' // retail = gloves, vapes, cues, chalk… (own income stream)
  price: number
  is_available: boolean
  stock: number // -1 = unlimited, 0 = out of stock, >0 = available (derived for combos)
  is_combo: boolean
  components?: MenuComponent[]
  cost?: number // modal; only returned to admins (combo = sum of ingredients)
}

export type PoolTable = {
  id: number
  name: string
  hourly_rate: number
  price1: number
  price2: number
  price3: number
  status: 'available' | 'occupied'
}

export type Session = {
  id: number
  table_id: number
  customer_id: number
  started_at: string
  ended_at?: string
  table_charge: number
  fnb_charge: number
  total_amount: number
  status: 'active' | 'completed'
  table_name: string
  hourly_rate: number
  rate_label: string
  customer_name: string
  customer_phone: string
  billing_type: 'open' | 'fixed'
  duration_minutes: number
  payment_method: string
}

export type Payment = {
  id: number
  started_at: string
  ended_at: string
  table_charge: number
  fnb_charge: number // food & drink only
  retail: number
  total_amount: number
  payment_method: string
  billing_type: string
  table_name: string
  customer_name: string
  customer_phone: string
  type: 'table' | 'walkin'
  source?: string // 'manual' = entered afterwards by an admin
}

export type Order = {
  id: number
  session_id: number
  menu_item_id: number
  quantity: number
  unit_price: number
  note: string
  created_at: string
  item_name: string
  item_category: string
}

export type DashboardData = {
  active_sessions: number
  available_tables: number
  total_tables: number
  today_revenue: number
}

export type BookingPageData = {
  tables: PoolTable[]
  customers: Customer[]
  active_sessions: Session[]
  price_labels: string[]
}

export type SessionDetailData = {
  session: Session
  orders: Order[]
  menu_items: MenuItem[]
}

export type ReceiptData = {
  session: Session
  orders: Order[]
  duration: string
}

export type FinancialSummary = {
  period: string
  table_charge: number
  fnb_charge: number // food & drink only
  retail: number
  total: number
  sessions: number
  cost: number // modal F&B + retail; owner (full) view only
  net: number // pendapatan bersih = total - cost; owner (full) view only
}

export type Expense = {
  id: number
  amount: number
  category: string
  description: string
  expense_date: string
  created_by: number
  created_at: string
  created_name: string
}

export type WalkinOrder = {
  id: number
  payment_method: string
  total: number
  note: string
  created_by: number
  created_at: string
  created_name: string
}

export type WalkinOrderItem = {
  id: number
  order_id: number
  menu_item_id: number
  item_name: string
  item_category: string
  quantity: number
  unit_price: number
}

export type TableStat = {
  table_name: string
  total: number
  sessions: number
}

export type HourStat = {
  hour: number
  sessions: number
  total: number
}

export type ChartData = {
  per_table: TableStat[]
  per_hour: HourStat[]
  year: number
  month: number
}

export type TableUsage = {
  table_name: string
  sessions: number
  total_hours: number
  avg_hours_per_use: number
  active_days: number
  avg_hours_per_day: number
}

export type ProductSale = {
  item_name: string
  item_category: string
  kind: 'fnb' | 'retail'
  qty_sold: number
  revenue: number
}

export type CustomerSpend = {
  customer_id: number
  name: string
  phone: string
  visits: number
  hours: number
  table: number
  fnb: number
  retail: number
  total: number
  last_visit: string
}

export type AnalyticsData = {
  year: number
  month: number
  table_usage: TableUsage[]
  product_sales: ProductSale[]
  customer_spend: CustomerSpend[]
}

export type ReportData = {
  period: string
  year: number
  month: number
  summaries: FinancialSummary[]
  grand: {
    table_charge: number
    fnb_charge: number
    retail: number
    total: number
    sessions: number
    cost: number
    net: number
  }
}
