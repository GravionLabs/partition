// What the app says about each registered flow; GET /v1/flows does not say it.
// internal/flow/web_test.go holds the names to those of flow.Builtin().

export type FlowGroup = 'issues' | 'tasks' | 'release' | 'other';

export const groups: { group: FlowGroup; title: string }[] = [
  { group: 'issues', title: 'Flows that deliver issues' },
  { group: 'tasks', title: 'Task flows' },
  { group: 'release', title: 'The flow of a release' },
  // Only of a dispatcher that is newer than the app.
  { group: 'other', title: 'Other flows' },
];

export const catalog: Record<string, { group: FlowGroup; purpose: string }> = {
  default: {
    group: 'issues',
    purpose: 'Delivers an issue as a pull request that is reviewed, fixed and merged.',
  },
  draft: {
    group: 'issues',
    purpose: 'Opens a pull request for an issue and hands it to a person to review and merge.',
  },
  report: {
    group: 'issues',
    purpose: 'Answers an issue with a report as a comment instead of a pull request.',
  },
  answer: { group: 'tasks', purpose: 'Gives one line about a repository.' },
  'red-base': {
    group: 'tasks',
    purpose: 'Looks for the cause of a red base and reports it as a bug.',
  },
  acceptance: {
    group: 'tasks',
    purpose: 'Tries the merged items in the running product and opens an issue for each fault.',
  },
  plan: {
    group: 'tasks',
    purpose: 'Compares the text of an issue with the code and proposes a better one.',
  },
  refine: {
    group: 'tasks',
    purpose: 'Compares one issue with the code and returns a new version of its text.',
  },
  'refine-answers': {
    group: 'tasks',
    purpose: 'Works the answers of a person into the proposed texts of issues.',
  },
  observe: {
    group: 'tasks',
    purpose: 'Looks at a period and reports what went wrong or cost too much.',
  },
  learn: {
    group: 'tasks',
    purpose: 'Proposes rules for review findings that come back.',
  },
  'project-review': {
    group: 'tasks',
    purpose: 'Reviews a repository as a project and checks the report with a second session.',
  },
  breakdown: {
    group: 'tasks',
    purpose: 'Proposes the issues of a Feature and checks them with a second session.',
  },
  triage: {
    group: 'tasks',
    purpose: 'Sorts a new issue of an outside author into fixed fields, without tools.',
  },
  candidate: {
    group: 'tasks',
    purpose: 'Tries the candidate of a release and reports for each criterion what works.',
  },
  'release-check': {
    group: 'tasks',
    purpose: 'Checks what a release published and reports for each point whether it holds.',
  },
  onboard: {
    group: 'tasks',
    purpose: 'Opens one pull request with what a repository lacks to be delivered.',
  },
  sync: {
    group: 'tasks',
    purpose: 'Solves the conflicts of a release pull request with the default branch.',
  },
  release: {
    group: 'release',
    purpose: 'Releases a repository through a tested candidate that a person approves.',
  },
};

export function described(name: string): { group: FlowGroup; purpose: string } {
  return Object.hasOwn(catalog, name)
    ? catalog[name]
    : {
        group: 'other',
        purpose: 'This version of the app has no description of this flow.',
      };
}
