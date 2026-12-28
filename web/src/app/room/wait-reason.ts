import type { ReadWaitingJob } from '../data/read';

/** Why a job waits, for the codes of the read side; another code is shown as it is. */
export function waitReason(
  job: Pick<ReadWaitingJob, 'reason' | 'needs' | 'open_items_bound' | 'repairs_red_base'>,
): string {
  const reason = codeReason(job);
  return job.repairs_red_base ? `Ahead, as it repairs a red base. ${reason}` : reason;
}

function codeReason(
  job: Pick<ReadWaitingJob, 'reason' | 'needs' | 'open_items_bound'>,
): string {
  const tags = job.needs?.length ? job.needs.join(', ') : '';
  switch (job.reason) {
    case 'paused':
      return 'New work is paused.';
    case 'daily_cost_limit':
      return 'The cost of the day has reached its limit.';
    case 'user_disabled':
      return 'Its user is switched off.';
    case 'not_granted':
      return 'The repository is not granted to its user.';
    case 'open_items_limit':
      return job.open_items_bound === 'all'
        ? 'Its repository has twice as many items in work as its limit, with those that wait for their merge.'
        : 'Its repository has as many items in work as its limit.';
    case 'no_worker':
      return 'No worker may work in this repository.';
    case 'no_worker_seen':
      return 'No worker was seen in the last two minutes.';
    case 'no_worker_with_tags':
      return tags
        ? `No worker that was seen has every tag it needs: ${tags}.`
        : 'No worker that was seen has the tags it needs.';
    case 'no_free_slot':
      return 'No suitable worker has a free slot.';
    case 'accounts_at_limit':
      return 'The accounts of every suitable worker are at their limit.';
    case 'slot_limit':
      return 'A suitable worker is held back by the limit of its slots.';
    case 'queued':
      return 'It is queued: just added, or behind another job of its item.';
    default:
      return job.reason || 'No reason is known.';
  }
}
