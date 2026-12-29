import type { ReadBlockedIssue, ReadState } from '../data/read';
import { blockerLinks } from './waits-for';
import {
  issue,
  itemRow,
  needsPerson,
  notStarted,
  priorityOf,
  stepTag,
  type Row,
} from './view';

/** The list **Blocked** of the control room. */
export interface BlockedList {
  /** Each group is its head and, below it, what waits for it, directly or over other issues. */
  rows: Row[];
  /** The blocked issues of the list; the blockers above them are not counted. */
  count: number;
}

interface Ref {
  repo: string;
  number: number;
}

interface Blocked extends Ref {
  entry: ReadBlockedIssue;
}

interface Group {
  head: Ref;
  /** How many blocked issues of the list it holds up, over any number of steps. */
  holds: number;
}

const keyOf = (repo: string, number: number) => `${repo}#${number}`.toLowerCase();

const refOf = (ref: string): Ref => {
  const [repo, number] = ref.split('#');
  return { repo, number: Number(number) };
};

const byRef = (a: Ref, b: Ref) => a.repo.localeCompare(b.repo) || a.number - b.number;

/** Below a blocker: high first and low last, then by number. */
const level = (e: ReadBlockedIssue) => (e.priority === 'high' ? 0 : e.priority === 'low' ? 2 : 1);
const bySibling = (a: Blocked, b: Blocked) => level(a.entry) - level(b.entry) || a.number - b.number || byRef(a, b);

/** Who waits for whom, by the key of the blocker; the circles of the state are kept. */
class Graph {
  readonly blocked: Map<string, Blocked>;
  /** The keys of the direct blockers of a blocked issue. */
  readonly waits = new Map<string, string[]>();
  private readonly held = new Map<string, string[]>();
  /** A blocker as the state references it. */
  readonly refs = new Map<string, Ref>();

  constructor(entries: ReadBlockedIssue[]) {
    this.blocked = new Map(
      entries.map((e) => [keyOf(e.repo, e.number), { repo: e.repo, number: e.number, entry: e }]),
    );
    for (const [key, { entry }] of this.blocked) {
      const blockers = new Map(entry.blockers.map((ref) => [ref.toLowerCase(), refOf(ref)]));
      this.waits.set(key, [...blockers.keys()]);
      for (const [blocker, ref] of blockers) {
        this.refs.set(blocker, ref);
        this.held.set(blocker, [...(this.held.get(blocker) ?? []), key]);
      }
    }
  }

  /** The blocked issues a key holds up, over any number of steps, without itself. */
  reach(from: string): Set<string> {
    const found = new Set<string>();
    const next = [from];
    for (let key = next.pop(); key !== undefined; key = next.pop()) {
      for (const held of this.held.get(key) ?? []) {
        if (!found.has(held)) {
          found.add(held);
          next.push(held);
        }
      }
    }
    found.delete(from);
    return found;
  }
}

/**
 * The heads of the groups, in the order of the list: every blocker that is itself not blocked,
 * and for what only circles hold up, the issue of a circle that holds up the most.
 */
function groups(graph: Graph, shown: (key: string) => boolean): Group[] {
  const reached = new Set<string>();
  const found: (Group & { reach: Set<string> })[] = [];
  const add = (head: Ref, key: string) => {
    const reach = graph.reach(key);
    reach.forEach((k) => reached.add(k));
    found.push({ head, reach, holds: [...reach].filter(shown).length });
  };
  for (const [key, ref] of graph.refs) {
    if (!graph.blocked.has(key)) {
      add(ref, key);
    }
  }
  const inCircles = [...graph.blocked]
    .filter(([key]) => !reached.has(key))
    .map(([key, b]) => ({ key, ref: b, holds: graph.reach(key).size }))
    .sort((a, b) => b.holds - a.holds || byRef(a.ref, b.ref));
  for (const { key, ref } of inCircles) {
    if (!reached.has(key)) {
      reached.add(key);
      add(ref, key);
    }
  }
  return found
    .filter((g) => g.holds > 0 || shown(keyOf(g.head.repo, g.head.number)))
    .sort((a, b) => b.holds - a.holds || byRef(a.head, b.head));
}

/**
 * The tree of the members of a group below its head. An issue is placed after all members it
 * waits for, below the deepest of them; in a circle, below what is placed already.
 */
function tree(graph: Graph, head: string, members: string[]): Map<string, string[]> {
  const depth = new Map([[head, 0]]);
  const children = new Map<string, string[]>();
  const open = new Set(members);
  const sorted = [...members].sort((a, b) => bySibling(graph.blocked.get(a)!, graph.blocked.get(b)!));
  while (open.size) {
    const reachable = sorted.filter(
      (k) => open.has(k) && graph.waits.get(k)!.some((b) => depth.has(b)),
    );
    const next =
      reachable.find((k) => graph.waits.get(k)!.every((b) => b === k || !open.has(b))) ??
      reachable[0];
    const parent = graph.waits
      .get(next)!
      .filter((b) => depth.has(b))
      .reduce((a, b) => (depth.get(b)! > depth.get(a)! ? b : a));
    open.delete(next);
    depth.set(next, depth.get(parent)! + 1);
    children.set(parent, [...(children.get(parent) ?? []), next]);
  }
  for (const list of children.values()) {
    list.sort((a, b) => bySibling(graph.blocked.get(a)!, graph.blocked.get(b)!));
  }
  return children;
}

/**
 * The blocked issues, grouped by what holds them up. `repo` narrows them, "" is every
 * repository; what they wait for is shown also when it is in another one.
 */
export function blockedList(state: ReadState, repo: string): BlockedList {
  const graph = new Graph(state.blocked_issues ?? []);
  const items = new Map(state.items.map((i) => [keyOf(i.repo, i.number), i]));
  const running = new Set(state.leases.map((l) => keyOf(l.repo, l.number)));
  const shown = (key: string) => {
    const b = graph.blocked.get(key);
    return !!b && (!repo || b.repo === repo);
  };
  const listed = new Set<string>();

  const issueRow = (key: string, depth: number, parent: string | undefined): Row => {
    const { entry } = graph.blocked.get(key)!;
    const item = items.get(key);
    // Without a parent it heads a circle, and `also` would name what it stands below.
    const others = graph.waits.get(key)!.filter((b) => b !== parent && b !== key);
    const under = parent && graph.refs.get(parent)!;
    return {
      ...itemRow(entry, item, `blocked-${key}`, '', undefined, entry.title),
      step: item ? stepTag(item.step) : notStarted,
      depth,
      under: under
        ? blockerLinks(entry.repo, [`${under.repo}#${under.number}`])[0].text
        : undefined,
      blockers: others.map((b) => `${graph.refs.get(b)!.repo}#${graph.refs.get(b)!.number}`),
      ...priorityOf(entry),
      change: entry,
      // A handed-over one has its page; any other is no item.
      ...(item?.waits_for_blockers
        ? {}
        : { route: undefined, href: issue(entry.repo, entry.number) }),
    };
  };

  const headRow = ({ head, holds }: Group): Row => {
    const key = keyOf(head.repo, head.number);
    const item = items.get(key);
    const does = [
      `Holds up ${holds}`,
      ...(item && needsPerson(item) ? ['needs you'] : []),
      ...(running.has(key) ? ['running'] : []),
    ].join(' · ');
    if (graph.blocked.has(key)) {
      // The head of a circle is a blocked issue itself.
      const row = issueRow(key, 0, undefined);
      const waits = blockerLinks(head.repo, row.blockers!).map((l) => l.text);
      const also = waits.length ? ` · waits for ${waits.join(', ')}` : '';
      return { ...row, line: does + also, blockers: undefined };
    }
    const ref = `${head.repo}#${head.number}`;
    return {
      ...itemRow(item ?? head, item, `holds-${key}`, does, undefined, item?.title ?? ref),
      // The blocker may be listed also under Running or Needs you.
      key: `holds ${key}`,
      depth: 0,
      ...(item ? { step: stepTag(item.step) } : { route: undefined, href: issue(head.repo, head.number) }),
    };
  };

  const rows = groups(graph, shown).flatMap((group) => {
    const head = keyOf(group.head.repo, group.head.number);
    const circle = graph.blocked.has(head);
    if (circle) {
      listed.add(head);
    }
    const members = [...graph.reach(head)].filter((k) => !listed.has(k));
    members.forEach((k) => listed.add(k));
    const children = tree(graph, head, members);
    // What leads to no issue of the list is left out.
    const below = (parent: string, depth: number): Row[] =>
      (children.get(parent) ?? []).flatMap((key) => {
        const under = below(key, depth + 1);
        return shown(key) || under.length ? [issueRow(key, depth, parent), ...under] : [];
      });
    return [headRow(group), ...below(head, 1)];
  });

  return { rows, count: [...graph.blocked.keys()].filter(shown).length };
}
