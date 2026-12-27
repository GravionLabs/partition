/**
 * The settings of GET /v1/settings; `flow:<policy>` holds the limits of a policy of flows,
 * `task:<kind>` those of a kind of task, `backup` the times of the backup.
 */
export type SettingName =
  | 'daily_cost_limit'
  | 'schedule'
  | 'repository'
  | 'accept_label'
  | 'skip_labels'
  | 'worker_defaults'
  | 'worker'
  | 'backup'
  | `flow:${string}`
  | `task:${string}`;
