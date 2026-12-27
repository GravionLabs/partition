/** The settings of GET /v1/settings; `flow:<policy>` holds the limits of a policy of flows. */
export type SettingName =
  | 'daily_cost_limit'
  | 'schedule'
  | 'repository'
  | 'accept_label'
  | 'skip_labels'
  | 'worker_defaults'
  | 'worker'
  | `flow:${string}`;
