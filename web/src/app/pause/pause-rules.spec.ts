import { pauseRefusals, refusal, unknownOutcome } from './pause-rules';

describe('refusal', () => {
  it('says the sentence of a code it knows, whatever the status', () => {
    expect(refusal('pause', 403, 'no_right')).toBe(pauseRefusals['no_right']);
  });

  it('says that the outcome is not known after a failure of the dispatcher', () => {
    expect(refusal('unpause', 502)).toBe(`The dispatcher failed, so ${unknownOutcome}`);
  });

  it('names the status and a code it does not know', () => {
    expect(refusal('pause', 409, 'toString')).toBe(
      'The dispatcher refused the pause (status 409, code toString).',
    );
    expect(refusal('unpause', 404)).toBe('The dispatcher refused the unpause (status 404).');
  });
});
