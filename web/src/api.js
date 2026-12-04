async function request(method, path, body) {
  const response = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (response.status === 204) return null
  const data = await response.json().catch(() => ({}))
  if (!response.ok) {
    throw new Error(data.error || `HTTP ${response.status}`)
  }
  return data
}

export const api = {
  users: () => request("GET", "/users"),
  createUser: (email) => request("POST", "/users", { email }),
  updateUser: (id, email) => request("PUT", `/users/${id}`, { email }),
  deleteUser: (id) => request("DELETE", `/users/${id}`),
  webhooks: () => request("GET", "/webhooks"),
  createWebhook: (webhook) => request("POST", "/webhooks", webhook),
  updateWebhook: (id, webhook) => request("PUT", `/webhooks/${id}`, webhook),
  deleteWebhook: (id) => request("DELETE", `/webhooks/${id}`),
  deliveries: () => request("GET", "/deliveries"),
  createSink: () => request("POST", "/sink/api/session", { status_code: 200 }),
}

export const events = ["user.created", "user.updated", "user.deleted"]

export function captureURL(uuid) {
  return `${window.location.protocol}//${window.location.hostname}:8089/${uuid}`
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text)
    return
  } catch {
    const area = document.createElement("textarea")
    area.value = text
    area.setAttribute("readonly", "")
    area.style.position = "fixed"
    area.style.left = "-9999px"
    document.body.appendChild(area)
    area.select()
    const ok = document.execCommand("copy")
    area.remove()
    if (!ok) throw new Error("Could not copy the webhook URL")
  }
}
