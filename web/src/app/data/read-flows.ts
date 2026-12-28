// The answer of GET /v1/flows (schema/protocol/read-flows.schema.json), which read.ts gives on.

/** The answer of GET /v1/flows: the registered flows and the routes that lead to them. */
export interface ReadFlows {
  version: number;
  flows: { name: string; latest: number; versions: ReadFlowVersion[] }[];
  /** Those the reader may see, in the order they are tried. */
  routes: ReadRoute[];
}

export interface ReadFlowVersion {
  version: number;
  steps: {
    name: string;
    kind: 'start' | 'session' | 'wait' | 'merge' | 'person' | 'end';
    role?: string;
    other_roles?: string[];
    /** A policy may switch the step off. */
    optional?: boolean;
  }[];
  /** `from` is `*` for every step but the one it leads to and those that end an item. */
  transitions: {
    from: string;
    to: string;
    cause: string;
    disturbance?: boolean;
    /** A way of the main way of the flow. */
    main?: boolean;
  }[];
}

export interface ReadRoute {
  /** Both absent for the default route. */
  repo?: string;
  label?: string;
  policy: string;
  flow: string;
  version: number;
  steps_off: string[];
  gates: string[];
}
