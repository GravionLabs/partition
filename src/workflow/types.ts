// The loaded frontmatter, defaults applied. `schema/workflow.schema.json` is the source of truth; these types
// describe what it lets through.
export type Target = string | { gates: string[]; then: string };

export type GateWord = 'pass' | 'fail' | 'usage' | 'retry' | 'owner';
export type GateRule = 'set-aside' | 'stop' | 'retry' | 'handover';

export interface Stage {
  name: string;
  role: string;
  on: Record<string, Target>;
}

export interface Role {
  tier?: 'fast' | 'standard' | 'strong' | 'issue';
  model?: string;
  harness: 'claude' | 'copilot';
  effort?: string;
  tools: { allow: string[]; deny: string[] };
  prompt: string;
}

export interface Gate {
  command: string;
  args: string[];
  timeoutMinutes: number;
  onResult: Record<Exclude<GateWord, 'pass'>, GateRule>;
  env: { item: string; stage: string };
}

export interface WorkflowConfig {
  version: 1;
  tracker: {
    kind: 'github';
    stagePrefix: string;
    dispatch: { labels: string[]; excludeLabels: string[] };
  };
  stages: Stage[];
  results: {
    session: Record<string, { description?: string; argument: 'required' | 'optional' | 'none' }>;
    gate: Record<GateWord, { exit: number }>;
  };
  roles: Record<string, Role>;
  gates: Record<string, Gate>;
  limits: {
    fixRounds: number;
    reviewAttempts: number;
    sessionMinutes: number;
    mergeMinutes: number;
    handoverMinutes: number;
    harnessWaitsMinutes: number[];
    retry: { max: number; backoffMinutes: number[] };
  };
  humanGates: {
    protectedPaths: string[];
    mergeRisk: 'low' | 'medium' | 'high';
    releasePullRequest: 'owner';
    interactiveLabel: string;
  };
  triage?: { role: string; triggers: string[]; actions: string[] };
  concurrency: {
    perBaseBranch: number;
    acrossRepositories: boolean;
    maxSessions: number;
    mergedMeanwhile: boolean;
  };
  continuation?: { prompt: string; max: number };
}
