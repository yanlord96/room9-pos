# Deploying on Railway (backup server)

Used while the Biznet GIO server is down. Railway builds the same `Dockerfile`
(`railway.json`) and starts with its **own, empty database**.

## One-time setup

1. railway.com → **New Project → Deploy from GitHub repo** → pick `room9`, branch `main`.
2. Open the service → **Settings → Volumes → Add volume**, mount path **`/data`**.
   Without a volume every redeploy wipes the database.
3. **Variables** → add `OWNER_PASSWORD` (same as on Biznet). `PORT` is set by Railway;
   `DB_PATH=/data/room9.db` is already the image default.
4. **Settings → Networking → Generate domain**. Open it and log in with
   `admin` / `admin123`, then change the passwords on the Users page.
5. Set up tables, prices and menu (or skip this and import Biznet's data first, see below).

Every push to `main` redeploys automatically.

## During the outage

Payments → **Input transaksi**: enter notebook transactions.
- *Sudah selesai*: start + end time, table charge is calculated (tap *ubah* to type what
  was actually paid), F&B items, payment method.
- *Masih berjalan*: the table becomes occupied from the start time; finish it from the
  Dashboard as usual.

Entered transactions are tagged **Manual** on the Payments page.

## When Biznet is back

1. On the Biznet VPS, take a consistent copy of its database:
   ```bash
   cd ~/room9-pos && sudo sqlite3 data/room9.db ".backup data/biznet-export.db"
   ```
   (no sqlite3 there? use the newest file in `data/backups/` instead), then download it,
   e.g. `scp user@103.103.22.89:~/room9-pos/data/biznet-export.db .`
2. Railway app → Payments → **Import** → choose the file, owner password → **Cek dulu**
   shows what will be added → **Import**.
   - Railway backs up its own database first (`/data/backups/pre-import-*.db`).
   - Customers match by phone, tables and menu by name; existing ones keep Railway's
     prices/stock. Completed transactions, walk-ins and expenses are added.
   - Importing the same (or a newer) file again only adds what's new.
   - Sessions still running in the file are listed and skipped.
3. To move back to Biznet afterwards, go the other way: on Railway, Payments → Import →
   owner password → **Download database server ini**, then import that file on Biznet.
   Biznet backs itself up first. Only what was entered on Railway is added — the rows
   Railway got from Biznet are recognised and skipped, and importing again is safe.

## Daily email report

Every day at 07:00 WIB the server emails yesterday's summary (revenue, table / F&B,
modal and net, payment methods, per table, best-selling F&B, expenses, month-to-date
target progress) to the owners. No tax figures.

### On Railway (Hobby blocks SMTP) — use Brevo, free

1. Sign up at brevo.com (free plan: 300 emails/day; this needs 1).
2. **Senders, domains & dedicated IPs → Senders → Add a sender**: your Gmail address,
   then click the confirmation link Brevo emails you.
3. **SMTP & API → API keys → Generate a new API key**, copy it.
4. Railway → Variables:

| Variable | Value |
| --- | --- |
| `SMTP_EMAIL` | the Gmail you verified as sender in Brevo |
| `BREVO_API_KEY` | the API key (starts with `xkeysib-`) |
| `REPORT_EMAILS` | recipients, comma separated: `owner1@gmail.com,owner2@gmail.com` |
| `REPORT_HOUR` | optional, default `7` (WIB) |

The first email may land in spam — mark it "Not spam".

### On Biznet (or Railway Pro) — Gmail SMTP

Same as above but `SMTP_PASSWORD` = a Gmail **app password** (Google Account → Security →
2-Step Verification → App passwords) instead of `BREVO_API_KEY`. If both are set, Brevo is used.

### Off-site backup in the email

Railway Hobby has no volume backups, so every daily email also carries a zipped copy of
the whole database (`room9-backup-YYYY-MM-DD-HHMM.zip`, a few KB now). Keep those emails.
If Railway ever loses the data, start a new server and upload the newest zip in
Payments → **Import** (it accepts the .zip as-is). `REPORT_ATTACH_DB=false` turns it off.

### Testing

Until the variables are set the report is simply off. Reports → **Laporan email**
previews any day's email and **Kirim sekarang** sends it immediately; errors (wrong key,
unverified sender, blocked SMTP) are shown there.
