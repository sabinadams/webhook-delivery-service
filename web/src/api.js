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
}

export const events = ["user.created", "user.updated", "user.deleted"]

export const sinkURL =
  "http://127.0.0.1:8089/s/11111111-2222-3333-4444-555555555555"
