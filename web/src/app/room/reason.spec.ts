import { handoverSteps } from './handover-action';
import { handover, handoverSentences } from './reason';

describe('a handover for checks GitHub did not start', () => {
  it('has its sentence and leads to the checks', () => {
    expect(handoverSentences['checks_not_started']).toBe('GitHub did not start the checks.');
    expect(handoverSteps['checks_not_started']).toBe('open_checks');
  });
});

describe('a handover that only a person can solve', () => {
  const reason =
    'only a person can solve this; the step to take: Pay the invoice; handed over before because: checks red';

  it('shows the step, with the whole reason on demand', () => {
    expect(handover('needs_person', reason)).toEqual({
      line: 'Only a person can solve this: Pay the invoice',
      detail: reason,
      coded: true,
    });
  });
});
