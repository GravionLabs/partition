import { handoverSteps } from './handover-action';
import { handoverSentences } from './reason';

describe('a handover for checks GitHub did not start', () => {
  it('has its sentence and leads to the checks', () => {
    expect(handoverSentences['checks_not_started']).toBe('GitHub did not start the checks.');
    expect(handoverSteps['checks_not_started']).toBe('open_checks');
  });
});
