/**
 * Pure filter and quarantine preview helpers for Admin UI v2 Operations triage.
 */

export function buildReviewQueueQuery({ namespace, status, owner, sourceId }) {
  const params = new URLSearchParams({ ns: (namespace || 'default').trim() || 'default' })
  if (status && status.trim()) params.set('status', status.trim())
  if (owner && owner.trim()) params.set('owner', owner.trim())
  if (sourceId && sourceId.trim()) params.set('source_id', sourceId.trim())
  return `/admin/api/review/queue?${params.toString()}`
}

export function summarizeQuarantinePlan(plan) {
  const candidates = Array.isArray(plan?.candidates) ? plan.candidates : []
  const quarantined = candidates.filter((c) => c.applied || c.already_quarantined).length
  return {
    totalCandidates: candidates.length,
    quarantinedCount: quarantined,
    dryRun: Boolean(plan?.dry_run),
  }
}
