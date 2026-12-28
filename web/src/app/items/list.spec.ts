import { item } from '../../testing/dispatcher';
import { entry } from './list';

describe('an entry of the list of items', () => {
  it('says why a handover of a replay run needs nobody', () => {
    const handed = { ...item(1, 'handover'), inactive: 'replay_run' };

    expect(entry(handed).note).toBe('Handed over in a replay run');
  });
});
