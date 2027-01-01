/** The switches of a repository: what each is called and what partition then does. */
export const switches = [
  {
    key: 'close_issues',
    label: 'Close the issue of a merged item',
    says: 'partition closes the issue when its item is merged.',
  },
  {
    key: 'delete_branches',
    label: 'Delete the branch of a merged item',
    says: 'partition deletes the branch of an item after its merge.',
  },
  {
    key: 'flaky_issues',
    label: 'Issues for flaky checks',
    says: 'partition writes an issue for a check that fails and passes on the same commit.',
  },
  {
    key: 'red_base_issues',
    label: 'Bug issues for a red base',
    says: 'partition writes a bug issue when a check of the base branch fails.',
  },
  {
    key: 'red_base_repairs',
    label: 'Release the repair of a red base without a person',
    says: 'partition releases the issue that repairs a red base itself, and nobody has to accept it.',
  },
  {
    key: 'dependency_issues',
    label: 'Issues for dependency alerts',
    says: 'partition writes an issue for dependency alerts that stayed open.',
  },
  {
    key: 'proposals',
    label: 'Proposals from reports',
    says: 'partition writes proposals for improvements from the reports of its sessions.',
  },
  {
    key: 'breakdown_issues',
    label: 'Sub-issues from breakdowns',
    says: 'partition writes the issues of a done breakdown as proposed sub-issues of its Feature.',
  },
  {
    key: 'accept_by_label',
    label: 'Accept an issue by a label',
    says: 'partition accepts the text of an issue when a person with write access sets the accepted label.',
  },
  {
    key: 'observe_patterns',
    label: 'Observe patterns of disturbances',
    says: 'partition looks for disturbances that come back and reports the pattern.',
  },
  {
    key: 'plan_issues',
    label: 'Planning sessions',
    says: 'partition plans an issue with the plan label and writes its sub-issues.',
  },
  {
    key: 'refine_issues',
    label: 'Refine runs',
    says: 'partition starts a session that refines the issues with the refine label.',
  },
  {
    key: 'refine_write',
    label: 'Write clear refinements without a person',
    says: 'partition writes a refined text without an open question into its issue. A person still accepts the issue.',
  },
  {
    key: 'refine_split',
    label: 'Split issues without a person',
    says: 'partition also creates the parts of a split without an open question. A person still accepts each part.',
  },
  {
    key: 'refine_proposals',
    label: 'Refine proposals of project reviews',
    says: 'partition gives the proposals of a project review the refine label, so a refine run takes them.',
  },
  {
    key: 'refine_on_label',
    label: 'Refine runs shortly after the label',
    says: 'partition starts a refine run shortly after an issue gets the refine label.',
  },
  {
    key: 'sandbox',
    label: 'Sandbox of replays',
    says: 'partition takes the repository as one in which closed issues may be delivered again.',
  },
] as const;

export type Switch = (typeof switches)[number]['key'];
