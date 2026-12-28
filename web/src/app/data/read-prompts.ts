/** One text of a prompt in force. */
export interface ReadPromptText {
  source: 'default' | 'file' | 'stored';
  /** The entries of the configuration that name a file with it. */
  where?: string[];
  text: string;
}

/** A change of a stored prompt; `text` is null for its removal. */
export interface ReadPromptVersion {
  version: number;
  text: string | null;
  by: string;
  at: string;
}

/** The sessions that get a text the flow adds. */
export interface ReadPromptPart {
  roles: string[];
  when: string;
  /** The role whose prompt the text stands in for; else it is added to the prompt. */
  replaces?: string;
  /** That role has a text of its own, which is used instead of this one. */
  yields?: boolean;
}

/** The prompt of a role, or a text the flow adds to one, in GET /v1/prompts. */
export interface ReadPrompt {
  /** The name of the role or of the added text. */
  role: string;
  /** Absent for the prompt of a role. */
  part?: ReadPromptPart;
  placeholders: string[];
  /** The fields of the result a stored text must ask for. */
  fields?: string[];
  source: 'default' | 'file' | 'stored';
  texts: ReadPromptText[];
  /** What a removal of the stored text brings back. */
  otherwise?: ReadPromptText[];
  /** The built-in text, only when one role is asked for. */
  default?: string;
  /** The built-in text is another than when the text was stored; absent when that is not known. */
  default_changed?: boolean;
  revision: number;
  by?: string;
  at?: string;
  /** Only when one role is asked for. */
  versions?: ReadPromptVersion[];
}

/** The answer of GET /v1/prompts. */
export interface ReadPrompts {
  version: number;
  may_change: boolean;
  required_role: string;
  prompts: ReadPrompt[];
}
