// Pure helpers for Admin UI v3 live SSE event buffering and API key payloads.

/**
 * Append a parsed SSE event to a bounded ring buffer (newest first, deduped by id).
 * @param {Array<Record<string, unknown>>} current
 * @param {Record<string, unknown>} event
 * @param {number} [maxItems=50]
 */
export function appendLiveEvent(current, event, maxItems = 50) {
  if (!event || typeof event !== 'object') return Array.isArray(current) ? current : []
  const list = Array.isArray(current) ? current : []
  const id = String(event.id || '')
  const deduped = id ? list.filter((item) => String(item?.id || '') !== id) : list
  return [event, ...deduped].slice(0, Math.max(1, maxItems))
}

/**
 * Build a validated POST /admin/api/keys payload from form inputs.
 * @param {{ name?: string, tenant?: string, read?: boolean, write?: boolean, admin?: boolean, ttlSeconds?: string|number }} form
 */
export function buildAPIKeyCreatePayload(form) {
  const tenant = String(form?.tenant || '').trim()
  const name = String(form?.name || '').trim()
  const permissions = []
  if (form?.read) permissions.push('read')
  if (form?.write) permissions.push('write')
  if (form?.admin) permissions.push('admin')
  const ttl = Number.parseInt(String(form?.ttlSeconds ?? ''), 10)
  /** @type {Record<string, unknown>} */
  const payload = {
    tenant,
    name,
    permissions: permissions.length > 0 ? permissions : ['read'],
  }
  if (Number.isFinite(ttl) && ttl > 0) {
    payload.ttl_seconds = ttl
  }
  return payload
}
