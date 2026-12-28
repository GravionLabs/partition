import type { ReadSetting } from '../data/read';
import type { Repository } from './repository';

/** What names a setting among all: its name and the repository or worker it is of. */
export const keyOf = (s: { name: string; repo?: string; user?: string; worker?: string }) =>
  `${s.name} ${s.repo?.toLowerCase() ?? ''} ${s.user ?? ''} ${s.worker ?? ''}`;

/** The listed repositories as their settings, and with what the person may do with each. */
export function repositoriesOf(settings: ReadSetting[], mayChange: (value: Repository) => boolean) {
  return {
    repositorySettings: settings,
    repositories: settings.map((setting) => ({
      repo: setting.repo!,
      setting,
      mayChange: mayChange(setting.value as Repository),
    })),
  };
}

/** The settings of both lists; of one that is in both, the later revision counts. */
export function newest(had: ReadSetting[], read: ReadSetting[]): ReadSetting[] {
  const all = new Map(had.map((s) => [keyOf(s), s]));
  for (const setting of read) {
    const old = all.get(keyOf(setting));
    if (!old || setting.revision >= old.revision) {
      all.set(keyOf(setting), setting);
    }
  }
  return [...all.values()];
}

/** The settings after all were read. A repository that is not listed any more is not the person's
 * to see, and the schedule of a removed worker is gone. */
export function readAnew(had: ReadSetting[], read: ReadSetting[]): ReadSetting[] {
  const listed = new Set(read.map(keyOf));
  return newest(
    had.filter(
      (s) => !['repository', 'schedule', 'worker'].includes(s.name) || listed.has(keyOf(s)),
    ),
    read,
  );
}
