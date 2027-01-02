// Holds the sentences of the app to the codes of the dispatcher: why a job waits, why a merge is
// refused, why an item was handed over, why an issue is not accepted, why a repository cannot be read and why a write is refused. A new code of the Go side without a sentence fails here.
import { limitsRefused } from "../settings/limits-page";
import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { handoverRefusals } from "../intake/handover";
import { intakeSentences } from "../intake/intake";
import { answerRefusals } from "../intake/refine-answers";
import { giveBackRefusals } from "../item/give-back";
import { dismissRefusals } from "../tasks/dismiss";
import { refusals as takeOverRefusals } from "../item/hand-over";
import { priorityRefusals } from "../item/priority";
import { pauseRefusals } from "../pause/pause-rules";
import { handoverSteps } from "../room/handover-action";
import { handoverSentences, mergeRefusals, ruleCodes } from "../room/reason";
import { unreadableSentences } from "../room/unreadable";
import { waitReason } from "../room/wait-reason";
import { kindSentences } from "../tasks/tasks";
import { limitRefusals } from "../settings/limit-form";
import { notListed } from "../settings/repository-add-form";
import { promptRefusals } from "../settings/prompt-change";
import {
  checkRefusals,
  partitionRefusals,
  updateRefusals,
} from "../room/update-rules";
import { refusals as settingRefusals } from "../settings/setting-save";
import { keptRefusals } from "../room/kept-removal";
import { workerRefusals } from "../settings/workers";

// `ng test` runs in web/.
const root = resolve(process.cwd(), "..");
const read = (file: string) => readFileSync(resolve(root, file), "utf8");
const goFiles = (folder: string) =>
  readdirSync(resolve(root, folder))
    .filter((file) => file.endsWith(".go") && !file.endsWith("_test.go"))
    .map((file) => `${folder}/${file}`);

/** The string constants of a folder whose names match, by name. */
function constants(folder: string, name: string): Map<string, string> {
  const found = new Map<string, string>();
  const declared = new RegExp(
    `^(?:const|\\t)\\s*(${name})\\s*=\\s*"(\\w+)"`,
    "gm",
  );
  for (const file of goFiles(folder)) {
    for (const [, constant, value] of read(file).matchAll(declared)) {
      found.set(constant, value);
    }
  }
  return found;
}

const protocolCodes = constants("internal/protocol", "Refused\\w+");

/**
 * The codes of `HandoverCodes` of internal/flow. A constant of the list has a value of its own, or
 * that of another one.
 */
function handoverCodes(): string[] {
  const source = read("internal/flow/handover.go");
  const list = /^var HandoverCodes = \[\]string\{\n([\s\S]*?)^\}/m.exec(source);
  expect(list, "no HandoverCodes in handover.go").not.toBeNull();
  const values = constants("internal/flow", "(?:Code|Refused)\\w+");
  return [...list![1].matchAll(/(Code\w+),/g)].map(([, constant]) => {
    const alias = new RegExp(`\\t${constant} = (Refused\\w+)`).exec(
      source,
    )?.[1];
    const value = values.get(alias ?? constant);
    expect(value, `${constant} has no value`).toBeDefined();
    return value!;
  });
}

/** The text of a function of a Go file as gofmt writes it, or of the whole file. */
function goSource(where: string): string {
  const [file, name] = where.split(":");
  const source = read(`internal/dispatcher/${file}`);
  if (!name) {
    return source;
  }
  const body = new RegExp(
    `^func (?:\\([^)]*\\) )?${name}\\b[\\s\\S]*?^}`,
    "m",
  ).exec(source);
  expect(body, `no function ${name} in ${file}`).not.toBeNull();
  return body![0];
}

/** The codes a part of the dispatcher refuses with. */
function codesOf(where: string): string[] {
  const source = goSource(where);
  const named = [...source.matchAll(/protocol\.(Refused\w+)/g)].map(
    ([, constant]) => {
      expect(
        protocolCodes.has(constant),
        `protocol.${constant} has no value`,
      ).toBe(true);
      return protocolCodes.get(constant)!;
    },
  );
  // As `refuse` of a handler and `refused` of a take-over and a give-back write them.
  const written = [
    ...source.matchAll(
      /\b(?:refuse\(\s*(?:http\.\w+|status),|refused\()\s*"(\w+)"/g,
    ),
  ].map(([, c]) => c);
  return [...named, ...written];
}

interface GoFunction {
  /** As `from` of a write names it: the file and the name. */
  file: string;
  name: string;
  /** The name and the type of the receiver of a method. */
  receiver?: string;
  type?: string;
  /** Without the lines of comment, which name functions too. */
  body: string;
}

/** Every function and method of internal/dispatcher. */
const functions: GoFunction[] = goFiles("internal/dispatcher").flatMap((path) =>
  read(path)
    .split(/^(?=(?:func|type|const|var) )/m)
    .flatMap((chunk) => {
      const declared = /^func (?:\((\w+) \*?(\w+)[^)]*\) )?(\w+)/.exec(chunk);
      if (!declared) {
        return [];
      }
      const [, receiver, type, name] = declared;
      const body = chunk.slice(declared[0].length).replace(/^\s*\/\/.*$/gm, "");
      return [{ file: path.split("/").pop()!, name, receiver, type, body }];
    }),
);

/**
 * Whether the caller calls the function. Go is not parsed: a name alone is a function, `x.name` a
 * method, one of its own type when `x` is the receiver of the caller. The store is another package.
 */
function calls(caller: GoFunction, f: GoFunction): boolean {
  const call = new RegExp(
    `(?:(\\w+)\\.)?\\b${f.name}(?:\\[[\\w.]+\\])?\\(`,
    "g",
  );
  return [...caller.body.matchAll(call)].some(([, on]) =>
    on === undefined || !f.type
      ? on === undefined && !f.type
      : on !== "store" && (on !== caller.receiver || f.type === caller.type),
  );
}

const isListed = (from: string[], f: GoFunction) =>
  from.includes(f.file) || from.includes(`${f.file}:${f.name}`);

/**
 * The functions that refuse with a code and are called from the listed ones, directly or through
 * others, and are not listed.
 */
function unlisted(from: string[]): string[] {
  const reached = new Set(functions.filter((f) => isListed(from, f)));
  // A set is walked with what is added to it on the way.
  for (const caller of reached) {
    functions.filter((f) => calls(caller, f)).forEach((f) => reached.add(f));
  }
  return [...reached]
    .filter(
      (f) => !isListed(from, f) && codesOf(`${f.file}:${f.name}`).length > 0,
    )
    .map((f) => `${f.file}:${f.name}`);
}

interface Write {
  /** The functions, or whole files, of internal/dispatcher that refuse it. */
  from: string[];
  /** The component that says what was refused. */
  app: string;
  sentences: Record<string, string>;
}

const issueWrite = {
  from: [
    "webissue.go",
    "personwrite.go:decodeBody",
    "personwrite.go:decodeBodyUpTo",
    "take.go:userOn",
  ],
  app: "intake/handover.ts",
  sentences: handoverRefusals,
};

const writes: Record<string, Write> = {
  "/v1/ready": issueWrite,
  "/v1/refine": issueWrite,
  // A read that is refused in words too; the list of the open issues is the same file.
  "/v1/open-issue": {
    from: ["openissues.go"],
    app: "intake/handover.ts",
    sentences: handoverRefusals,
  },
  "/v1/refine-answers": {
    from: [
      "refineweb.go",
      "webissue.go:issueHandlerUpTo",
      "personwrite.go:decodeBodyUpTo",
      "take.go:userOn",
    ],
    app: "intake/refine-answers.ts",
    sentences: answerRefusals,
  },
  "/v1/take-over": {
    from: [
      "takeover.go:takeOverHandler",
      "take.go:take",
      "take.go:mayTake",
      "take.go:goesOn",
      "take.go:errTakenOver",
      "take.go:userOn",
    ],
    app: "item/hand-over.ts",
    sentences: takeOverRefusals,
  },
  "/v1/give-back": {
    from: [
      "webwrites.go:giveBackHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
      "resume.go",
      "take.go:userOn",
    ],
    app: "item/give-back.ts",
    sentences: giveBackRefusals,
  },
  "/v1/dismiss-task": {
    from: [
      "webwrites.go:dismissTaskHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
      "dismiss.go",
      "take.go:userOn",
    ],
    app: "tasks/dismiss.ts",
    sentences: dismissRefusals,
  },
  // /v1/unpause is the same handler.
  "/v1/pause": {
    from: [
      "webwrites.go:pauseHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
    ],
    app: "pause/pause.ts",
    sentences: pauseRefusals,
  },
  "/v1/priority": {
    from: [
      "webwrites.go:priorityHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
    ],
    app: "item/priority.ts",
    sentences: priorityRefusals,
  },
  "/v1/update-workers": {
    from: [
      "webupdate.go",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
      "selfupdate.go:refuseDuringUpdate",
    ],
    app: "room/update-panel.ts",
    sentences: updateRefusals,
  },
  "/v1/check-update": {
    from: [
      "checkupdate.go",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
    ],
    app: "version-status.ts",
    sentences: checkRefusals,
  },
  "/v1/update-partition": {
    from: [
      "selfupdate.go",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
    ],
    app: "room/partition-update.ts",
    sentences: partitionRefusals,
  },
  "/v1/slots": {
    from: [
      "webwrites.go:slotsHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
      "personwrite.go:refuseValue",
    ],
    app: "settings/limit-form.ts",
    sentences: limitRefusals,
  },
  "/v1/settings": {
    from: [
      "settings.go:changeSettingHandler",
      "personwrite.go:decodeBodyUpTo",
      "personwrite.go:refuseValue",
      "settings.go:changeRepositorySetting",
    ],
    app: "settings/setting-save.ts",
    sentences: settingRefusals,
  },
  "/v1/prompts": {
    from: [
      "prompts.go:changePromptHandler",
      "personwrite.go:decodeBodyUpTo",
      "personwrite.go:refuseValue",
    ],
    app: "settings/prompt-change.ts",
    sentences: promptRefusals,
  },
  "/v1/workers": {
    from: [
      "webworkers.go:workerHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
      "personwrite.go:refuseValue",
    ],
    app: "settings/workers.ts",
    sentences: workerRefusals,
  },
  "/v1/kept-remove": {
    from: [
      "keptremove.go:keptRemoveHandler",
      "personwrite.go:decodeBody",
      "personwrite.go:decodeBodyUpTo",
    ],
    app: "room/kept-removal.ts",
    sentences: keptRefusals,
  },
  // A read that is refused in words too.
  "/v1/limits": {
    from: ["readlimits.go:limitsHandler"],
    app: "settings/limits-page.ts",
    sentences: limitsRefused,
  },
  "/v1/github/repositories": {
    from: ["reachable.go:repositoriesHandler"],
    app: "settings/repository-add-form.ts",
    sentences: notListed,
  },
};

/**
 * Codes without an entry in the sentences, and the code of the component that answers them. The
 * app builds its requests itself, so `invalid` and `too_large` are a fault of the app, and the
 * sentence that names the status does for them.
 */
const branches: Record<string, (app: string) => string> = {
  invalid: (app) =>
    app.endsWith("repository-add-form.ts")
      ? "answered with status"
      : app.endsWith("hand-over.ts")
        ? "refused the take-over (status"
        : app.endsWith("give-back.ts")
          ? "refused the give-back (status"
          : app.endsWith("dismiss.ts")
            ? "refused the dismissal (status"
            : "refused the change (status",
  too_large: (app) => branches["invalid"](app),
  no_item: () => "response.status === 404",
  invalid_value: () => "error === 'invalid_value'",
  changed_since: (app) =>
    app.endsWith("prompt-change.ts")
      ? "response.status === 409 && body.prompt"
      : "response.status === 409 && body.setting",
  worker_exists: () => "error === 'worker_exists'",
  no_user: () => "error === 'no_user'",
  running_sessions: () => "error === 'running_sessions'",
};

/**
 * Files that refuse what no page gets: repocheckweb.go and readsettingfigures.go refuse requests no
 * page makes yet (the page brings their sentences), autoupdate.go refuses the update the dispatcher
 * starts itself, which only its log tells.
 */
const notRead = ["repocheckweb.go", "readsettingfigures.go", "autoupdate.go"];

describe("the codes of the dispatcher", () => {
  const waits = constants("internal/protocol", "Wait[A-Z]\\w*");

  it.each([...waits.values()])("says why a job waits for %s", (reason) => {
    const sentence = waitReason({ reason });
    expect(sentence).not.toBe(reason);
    expect(sentence).not.toBe("No reason is known.");
  });

  const merges = [
    ...constants("internal/flow", "Refused\\w+").values(),
    ...goFiles("internal/dispatcher")
      .flatMap((file) => [...read(file).matchAll(/refuse\("(\w+)"\)/g)])
      .map(([, c]) => c),
  ];

  it.each([...new Set(merges)])(
    "says why a merge is refused with %s",
    (code) => {
      expect(Object.keys(mergeRefusals)).toContain(code);
    },
  );

  it("has a sentence for every code of a handover, and no other sentence", () => {
    const codes = handoverCodes();
    // Found, or the comparison would hold nothing.
    expect(codes).toContain("workflow_files");
    expect(codes.length).toBeGreaterThan(20);
    expect(Object.keys(handoverSentences).sort()).toEqual([...codes].sort());
  });

  it("has a step for every code of a handover, and no other step", () => {
    expect(Object.keys(handoverSteps).sort()).toEqual(handoverCodes().sort());
  });

  it.each(Object.entries(writes))(
    "has a sentence for every refusal of %s",
    (_, write) => {
      // Every request of a person is refused for an account without a link.
      const codes = new Set([
        "account_not_linked",
        ...write.from.flatMap(codesOf),
      ]);
      const app = read(`web/src/app/${write.app}`);
      const without = [...codes].filter(
        (code) =>
          !Object.hasOwn(write.sentences, code) &&
          !(
            Object.hasOwn(branches, code) &&
            app.includes(branches[code](write.app))
          ),
      );
      expect(without).toEqual([]);
      expect(
        unlisted(write.from),
        "refusing helpers missing in `from`",
      ).toEqual([]);
    },
  );

  it("knows every refusal of the protocol and every file that refuses", () => {
    // Found, or the checks above would hold nothing.
    expect(waits.size).toBeGreaterThan(5);
    expect(merges).toContain("gates");
    const listed = Object.values(writes).flatMap((w) => w.from);
    const sent = new Set(listed.flatMap(codesOf));
    const unread = new Set(notRead.flatMap(codesOf));
    expect(
      [...protocolCodes.values()].filter((c) => !sent.has(c) && !unread.has(c)),
    ).toEqual([]);
    const files = new Set(listed.map((where) => where.split(":")[0]));
    const refusing = goFiles("internal/dispatcher")
      .filter((file) => read(file).includes("protocol.Refused"))
      .map((file) => file.split("/").pop()!);
    expect(
      refusing.filter((file) => !files.has(file) && !notRead.includes(file)),
    ).toEqual([]);
  });

  it("has a sentence for every code of an unreadable repository, and no other sentence", () => {
    const codes = [
      ...constants("internal/protocol", "Unreadable[A-Z]\\w*").values(),
    ];
    // Found, or the comparison would hold nothing.
    expect(codes).toContain("read_failed");
    expect(Object.keys(unreadableSentences).sort()).toEqual(codes.sort());
  });

  it("has a sentence for every code of the intake, and no other sentence", () => {
    const codes = [...constants("internal/store", "Intake\\w+").values()];
    // Found, or the comparison would hold nothing.
    expect(codes).toContain("no_mark");
    expect(Object.keys(intakeSentences).sort()).toEqual(codes.sort());
  });

  it("has a sentence for every kind of task of internal/flow", () => {
    const kinds = goFiles("internal/flow").flatMap((file) =>
      [
        ...read(file).matchAll(/^\s*(?:const\s+)?Kind\w+\s*=\s*"([\w-]+)"/gm),
      ].map(([, k]) => k),
    );
    expect(kinds).toContain("red-base");
    expect(kinds.filter((kind) => !Object.hasOwn(kindSentences, kind))).toEqual(
      [],
    );
  });
});

it("counts as by rule the codes whose main action is to review and merge", () => {
  const merge = Object.keys(handoverSteps).filter(
    (code) => handoverSteps[code] === "review_merge",
  );
  expect([...ruleCodes].sort()).toEqual(merge.sort());
});
