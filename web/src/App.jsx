import { useEffect, useState } from "react"
import { api, captureURL, copyText, events } from "./api.js"

const field =
  "w-full rounded-lg border border-stone-300 bg-white px-3 py-2 text-sm text-stone-900 outline-none placeholder:text-stone-400 focus:border-teal-700 focus:ring-2 focus:ring-teal-700/20"
const primary =
  "rounded-lg bg-stone-900 px-3.5 py-2 text-sm font-medium text-white transition hover:bg-teal-800 disabled:cursor-not-allowed disabled:bg-stone-300"
const quiet =
  "rounded-lg px-2.5 py-1.5 text-sm text-stone-600 transition hover:bg-stone-200/70"
const danger = "rounded-lg px-2.5 py-1.5 text-sm text-rose-700 transition hover:bg-rose-50"

export default function App() {
  const [users, setUsers] = useState([])
  const [webhooks, setWebhooks] = useState([])
  const [deliveries, setDeliveries] = useState([])
  const [error, setError] = useState("")
  const [loading, setLoading] = useState(true)
  const [copied, setCopied] = useState(false)
  const [creating, setCreating] = useState(false)

  async function reload() {
    const [nextUsers, nextWebhooks, nextDeliveries] = await Promise.all([
      api.users(),
      api.webhooks(),
      api.deliveries(),
    ])
    setUsers(nextUsers)
    setWebhooks(nextWebhooks)
    setDeliveries(nextDeliveries)
  }

  useEffect(() => {
    reload()
      .catch((err) => setError(err.message))
      .finally(() => setLoading(false))
    const timer = setInterval(() => {
      reload().catch((err) => setError(err.message))
    }, 2000)
    return () => clearInterval(timer)
  }, [])

  async function run(action) {
    setError("")
    try {
      await action()
      await reload()
    } catch (err) {
      setError(err.message)
    }
  }

  return (
    <div className="min-h-screen">
      <header className="border-b border-stone-200/80 bg-white/80 backdrop-blur">
        <div className="mx-auto flex max-w-6xl items-end justify-between gap-6 px-6 py-5">
          <div>
            <p className="text-xs font-medium uppercase tracking-[0.2em] text-teal-800">Webhook desk</p>
            <h1 className="mt-1 text-2xl font-semibold tracking-tight text-stone-950">Users, subscriptions, and deliveries</h1>
          </div>
          <button
            type="button"
            disabled={creating}
            className="shrink-0 rounded-full border border-stone-300 bg-white px-4 py-2 text-sm font-medium text-stone-800 transition hover:border-teal-700 hover:text-teal-800 disabled:opacity-60"
            onClick={async () => {
              setError("")
              setCreating(true)
              try {
                const session = await api.createSink()
                const url = captureURL(session.uuid)
                try {
                  await copyText(url)
                } catch {
                  throw new Error(url)
                }
                setCopied(true)
                window.setTimeout(() => setCopied(false), 2000)
              } catch (err) {
                setError(err.message)
              } finally {
                setCreating(false)
              }
            }}
          >
            {copied ? "Copied" : "New webhook URL"}
          </button>
        </div>
      </header>

      <main className="mx-auto grid max-w-7xl items-start gap-6 px-6 py-8 lg:grid-cols-2">
        {error ? (
          <p className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800 lg:col-span-2">
            {error}
          </p>
        ) : null}
        <div className="space-y-6">
          <Users users={users} loading={loading} run={run} />
          <Webhooks users={users} webhooks={webhooks} loading={loading} run={run} />
        </div>
        <Deliveries deliveries={deliveries} loading={loading} />
      </main>
    </div>
  )
}

const statusTone = {
  delivered: "bg-teal-50 text-teal-900",
  pending: "bg-amber-50 text-amber-900",
  delivering: "bg-amber-50 text-amber-900",
  dead: "bg-rose-50 text-rose-800",
}

function formatBody(payload) {
  if (typeof payload === "string") return payload
  return JSON.stringify(payload, null, 2)
}

function Deliveries({ deliveries, loading }) {
  return (
    <section className="rounded-2xl border border-stone-200 bg-white p-5 shadow-sm shadow-stone-200/50 lg:sticky lg:top-6 lg:max-h-[calc(100vh-3rem)] lg:overflow-auto">
      <header className="mb-4 flex items-baseline justify-between">
        <h2 className="text-lg font-semibold tracking-tight">Deliveries</h2>
        <p className="font-mono text-xs text-stone-500">{loading ? "…" : deliveries.length}</p>
      </header>
      <ul className="space-y-3">
        {deliveries.map((item) => (
          <li key={item.id} className="rounded-xl border border-stone-200 px-3 py-3">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <p className="font-medium">{item.subject}</p>
              <span className={`rounded-full px-2 py-0.5 font-mono text-[11px] ${statusTone[item.status] || "bg-stone-100 text-stone-700"}`}>
                {item.status}
              </span>
            </div>
            <p className="mt-1 truncate font-mono text-xs text-stone-500">
              #{item.id} · {item.attempts} {item.attempts === 1 ? "attempt" : "attempts"} · {item.url}
            </p>
            {item.last_error ? <p className="mt-2 text-sm text-rose-800">{item.last_error}</p> : null}
            <pre className="mt-3 max-h-64 overflow-auto rounded-lg bg-stone-950 p-3 font-mono text-xs leading-relaxed text-stone-100">
              {formatBody(item.payload)}
            </pre>
          </li>
        ))}
        {!loading && deliveries.length === 0 ? (
          <li className="py-6 text-sm text-stone-500">No deliveries yet. Change a user to send one.</li>
        ) : null}
      </ul>
    </section>
  )
}

function Users({ users, loading, run }) {
  const [email, setEmail] = useState("")
  const [editing, setEditing] = useState(null)
  const [confirmID, setConfirmID] = useState(null)

  function beginEdit(user) {
    setEditing(user.id)
    setEmail(user.email)
    setConfirmID(null)
  }

  function reset() {
    setEditing(null)
    setEmail("")
  }

  return (
    <section className="rounded-2xl border border-stone-200 bg-white p-5 shadow-sm shadow-stone-200/50">
      <header className="mb-4 flex items-baseline justify-between">
        <h2 className="text-lg font-semibold tracking-tight">Users</h2>
        <p className="font-mono text-xs text-stone-500">{loading ? "…" : users.length}</p>
      </header>

      <ul className="divide-y divide-stone-100">
        {users.map((user) => (
          <li key={user.id} className="flex items-start justify-between gap-3 py-3">
            <div className="min-w-0">
              <p className="truncate font-medium">{user.email}</p>
              <p className="mt-0.5 font-mono text-xs text-stone-500">
                #{user.id} · {user.created_at}
              </p>
            </div>
            <div className="flex shrink-0">
              <button type="button" className={quiet} onClick={() => beginEdit(user)}>
                Edit
              </button>
              {confirmID === user.id ? (
                <button
                  type="button"
                  className={danger}
                  onClick={() =>
                    run(async () => {
                      await api.deleteUser(user.id)
                      if (editing === user.id) reset()
                      setConfirmID(null)
                    })
                  }
                >
                  Confirm
                </button>
              ) : (
                <button type="button" className={quiet} onClick={() => setConfirmID(user.id)}>
                  Delete
                </button>
              )}
            </div>
          </li>
        ))}
        {!loading && users.length === 0 ? <li className="py-6 text-sm text-stone-500">No users yet.</li> : null}
      </ul>

      <form
        className="mt-4 flex gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          const next = email.trim()
          if (!next) return
          run(async () => {
            if (editing) await api.updateUser(editing, next)
            else await api.createUser(next)
            reset()
          })
        }}
      >
        <input
          className={field}
          type="email"
          required
          placeholder="ada@example.com"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          aria-label="Email"
        />
        <button className={primary} type="submit">
          {editing ? "Save" : "Add"}
        </button>
        {editing ? (
          <button className={quiet} type="button" onClick={reset}>
            Cancel
          </button>
        ) : null}
      </form>
    </section>
  )
}

function Webhooks({ users, webhooks, loading, run }) {
  const empty = { user_id: "", url: "", secret: "", events: [...events] }
  const [form, setForm] = useState(empty)
  const [editing, setEditing] = useState(null)
  const [confirmID, setConfirmID] = useState(null)

  function beginEdit(hook) {
    setEditing(hook.id)
    setForm({
      user_id: String(hook.user_id),
      url: hook.url,
      secret: hook.secret,
      events: hook.events,
    })
    setConfirmID(null)
  }

  function reset() {
    setEditing(null)
    setForm(empty)
  }

  function toggleEvent(name) {
    setForm((current) => {
      const selected = new Set(current.events)
      if (selected.has(name)) selected.delete(name)
      else selected.add(name)
      return { ...current, events: events.filter((event) => selected.has(event)) }
    })
  }

  const byID = new Map(users.map((user) => [user.id, user.email]))

  return (
    <section className="rounded-2xl border border-stone-200 bg-white p-5 shadow-sm shadow-stone-200/50">
      <header className="mb-4 flex items-baseline justify-between">
        <h2 className="text-lg font-semibold tracking-tight">Webhooks</h2>
        <p className="font-mono text-xs text-stone-500">{loading ? "…" : webhooks.length}</p>
      </header>

      <ul className="space-y-3">
        {webhooks.map((hook) => (
          <li key={hook.id} className="rounded-xl border border-stone-200 px-3 py-3">
            <div className="flex items-start justify-between gap-3">
              <div className="min-w-0">
                <p className="truncate font-medium">{hook.url}</p>
                <p className="mt-0.5 text-sm text-stone-600">{byID.get(hook.user_id) || `user #${hook.user_id}`}</p>
              </div>
              <div className="flex shrink-0">
                <button type="button" className={quiet} onClick={() => beginEdit(hook)}>
                  Edit
                </button>
                {confirmID === hook.id ? (
                  <button
                    type="button"
                    className={danger}
                    onClick={() =>
                      run(async () => {
                        await api.deleteWebhook(hook.id)
                        if (editing === hook.id) reset()
                        setConfirmID(null)
                      })
                    }
                  >
                    Confirm
                  </button>
                ) : (
                  <button type="button" className={quiet} onClick={() => setConfirmID(hook.id)}>
                    Delete
                  </button>
                )}
              </div>
            </div>
            <div className="mt-2 flex flex-wrap gap-1.5">
              {hook.events.map((event) => (
                <span key={event} className="rounded-full bg-teal-50 px-2 py-0.5 font-mono text-[11px] text-teal-900">
                  {event}
                </span>
              ))}
            </div>
            <p className="mt-2 truncate font-mono text-xs text-stone-500">secret {hook.secret}</p>
          </li>
        ))}
        {!loading && webhooks.length === 0 ? <li className="py-6 text-sm text-stone-500">No webhooks yet.</li> : null}
      </ul>

      <form
        className="mt-4 space-y-3 border-t border-stone-100 pt-4"
        onSubmit={(event) => {
          event.preventDefault()
          const body = {
            user_id: Number(form.user_id),
            url: form.url.trim(),
            secret: form.secret.trim(),
            events: form.events,
          }
          run(async () => {
            if (editing) await api.updateWebhook(editing, body)
            else await api.createWebhook(body)
            reset()
          })
        }}
      >
        <label className="block text-sm">
          <span className="mb-1 block text-stone-600">User</span>
          <select
            className={field}
            required
            value={form.user_id}
            onChange={(event) => setForm({ ...form, user_id: event.target.value })}
          >
            <option value="">Choose a user</option>
            {users.map((user) => (
              <option key={user.id} value={user.id}>
                {user.email}
              </option>
            ))}
          </select>
        </label>
        <label className="block text-sm">
          <span className="mb-1 block text-stone-600">URL</span>
          <input
            className={field}
            required
            placeholder="https://example.com/hooks"
            value={form.url}
            onChange={(event) => setForm({ ...form, url: event.target.value })}
          />
        </label>
        <label className="block text-sm">
          <span className="mb-1 block text-stone-600">Secret</span>
          <input
            className={field}
            required
            value={form.secret}
            onChange={(event) => setForm({ ...form, secret: event.target.value })}
          />
        </label>
        <fieldset>
          <legend className="mb-1 text-sm text-stone-600">Events</legend>
          <div className="flex flex-wrap gap-2">
            {events.map((name) => {
              const on = form.events.includes(name)
              return (
                <label
                  key={name}
                  className={`cursor-pointer rounded-full border px-2.5 py-1 font-mono text-xs ${
                    on ? "border-teal-700 bg-teal-50 text-teal-900" : "border-stone-300 text-stone-500"
                  }`}
                >
                  <input className="sr-only" type="checkbox" checked={on} onChange={() => toggleEvent(name)} />
                  {name}
                </label>
              )
            })}
          </div>
        </fieldset>
        <div className="flex gap-2">
          <button className={primary} type="submit" disabled={form.events.length === 0 || users.length === 0}>
            {editing ? "Save webhook" : "Add webhook"}
          </button>
          {editing ? (
            <button className={quiet} type="button" onClick={reset}>
              Cancel
            </button>
          ) : null}
        </div>
      </form>
    </section>
  )
}
