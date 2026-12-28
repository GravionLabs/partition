/** What the settings page makes its pages of, and why the limit of a worker is read-only. */
import type { HxSettingsPage } from '@gravionlabs/helix-app';
import { isAdmin, isOperator, operates } from '../data/me';
import type { ReadMe, ReadSetting, ReadWorker } from '../data/read';
import type { Repository } from './repository';

export interface Card {
  id: string;
  page: string;
  title: string;
  setting: ReadSetting;
  mayChange: boolean;
  lines: string[];
  /** Why the card is read-only. */
  why: string;
}

/** The page of a worker: its schedule, its slots as the state has them and its limit by hand. */
export interface WorkerCard extends Card {
  user: string;
  name: string;
  /** Absent for a worker only its schedule names. */
  worker?: ReadWorker;
  /** Why the person may not set a limit; empty when they may. */
  limitWhy: string;
  /** What applies now and what comes next. */
  next: string[];
  /** The settings of this worker in the store. */
  values: ReadSetting;
}

/** Which role the limit of a worker lacks (docs/read.md, "Limit the slots of a worker"). */
export function limitWhy(me: ReadMe, user: string): string {
  if (operates(me, user)) {
    return '';
  }
  const operator = isOperator(me);
  const admin = isAdmin(me);
  if (user === me.user) {
    return admin
      ? 'Read-only: the operator role is missing; the admin role alone sets no limit.'
      : 'Read-only: the operator role is missing.';
  }
  if (operator) {
    return "Read-only: the admin role is missing, which another user's worker needs too.";
  }
  return admin
    ? 'Read-only: the operator role is missing; the admin role alone sets no limit.'
    : "Read-only: the operator and admin roles are missing, which another user's worker needs.";
}

/** A page of the view; what it shows is rendered by the item template of the settings page. */
export function page(
  entry: {
    id: string;
    group: string;
    title: string;
    order?: number;
    wide?: boolean;
  },
  ...parts: [section: string, item: string, label: string][]
): HxSettingsPage {
  const sections = parts.map(([title, item, label]) => ({
    id: title.toLowerCase(),
    title,
    items: [{ id: item, label, kind: 'readonly' as const, value: () => '' }],
  }));
  return { ...entry, sections: () => sections };
}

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
