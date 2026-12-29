// The stations of a software factory (software-factory.mdx) and where partition stands.
//
// A dashed box or line is planned and not built, and its box names the open issue. Whoever
// builds a station makes it solid here, and changes the table of software-factory.mdx
// and "Not built yet" of docs/running.md. A dotted box is outside partition: nothing of
// it is built or planned.
export interface Station { title: string; by: string; person?: boolean; planned?: boolean; outside?: boolean }

export const groups: { name: string; stations: Station[] }[] = [
  {
    name: 'Before the line',
    stations: [
      { title: 'Intake', by: 'ideas, bug reports, findings' },
      { title: 'Shaping', by: 'sessions propose the issues' },
      { title: 'Ready mark', by: 'a person accepts the text', person: true },
    ],
  },
  {
    name: 'The production line',
    stations: [
      { title: 'Build', by: 'a session implements' },
      { title: 'Verify', by: 'review, evidence, checks' },
      { title: 'Merge', by: 'the approved commit' },
    ],
  },
  {
    name: 'After the line',
    stations: [
      { title: 'Candidate and test', by: 'a session tries it' },
      { title: 'Release of software', by: 'a person approves', person: true },
      { title: 'Deployment', by: 'outside partition', outside: true },
      { title: 'Operation', by: 'outside partition', outside: true },
      { title: 'Learning', by: 'figures, findings, lessons' },
    ],
  },
];
