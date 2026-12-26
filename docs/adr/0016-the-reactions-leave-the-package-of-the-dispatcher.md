# ADR 0016: The reactions leave the package of the dispatcher

- Status: Proposed
- Date: 2026-12-26
- Issues: #906, #901
- Builds on: [ADR 0004](0004-events-dispatcher-workers-and-jobs.md)

## Context

`internal/dispatcher` holds the API for workers and people, the read side and the reactions to events in one package: 85 files with about 24,000 lines, and 135 test files with about 34,000. Inside a Go package everything can use everything, so nothing keeps the parts apart. Every change of the package runs all its tests, which took 12 to 16 minutes in four runs of the gate on `laptop` under load, 2026-12-26.

The question of #906 was where to cut, with the read side as the first candidate. The code was read with the type checker of Go at `befdf5e5`; a name counts once, fields included.

**The package has two centers.** `Server` answers HTTP, `Reactor` handles events. Only `webissue.go` and `allowedpaths.go` have methods of both.

| Part | Files | Lines, about |
| :-- | --: | --: |
| Reactions: `Reactor` and what only it uses | 47 | 15,000 |
| API: `Server` and what only it uses, the read side included | 25 | 6,100 |
| Used by both: the repositories and their settings, the check of a repository, protected paths, and the two mixed files | 6 | 1,900 |

The other 7 files are used by `cmd/partition` only, such as certificates, notifications and `revert`.

**What crosses the borders:**

| Border | Names one way | Names the other way |
| :-- | :-- | :-- |
| Reactions and API | the reactions use 4 of the API: `Loop` with two fields, `jobPrefix` | the API uses 42 of the reactions: 16 are event types, 18 belong to the proposals and to taking an item over |
| Read side and the rest of the API | the read side uses 48, of which 35 are fields, nearly all of the struct `Server` | the rest uses 46, mostly the handlers it mounts and their caches |

**What changes together.** Of 220 commits of 30 days that touched the package, 160 changed code that is no test, sorted by the files of today. 32 of these (20 %) changed the API and the reactions, 90 (56 %) only one of the two and nothing shared. Of 96 that changed the API, 35 (36 %) changed the read side and the rest of it together.

## Decision

**The reactions move to a package `internal/reactor`. The API with its read side stays in `internal/dispatcher`. Neither imports the other: what both need moves below them, and `cmd/partition` connects the two.**

```text
cmd/partition ──> internal/dispatcher (API, read side) ──┐
      │                                                  ├──> internal/repositories, internal/events, internal/store
      └─────────> internal/reactor (reactions) ──────────┘
```

- The API calls a reaction only through an interface it declares itself, as `IssueWrites` is today.
- A test checks that neither package imports the other, also not through its tests.
- The read side is not cut out now. It shares the struct `Server` with the rest of the API, so a package of its own needs that struct taken apart first, for a border that a third of the changes would cross.

### Steps

Each is a pull request of its own that moves code and changes no behavior. After each one the package builds and the work can stop.

1. The event types the reactions write move to `internal/events`, where the other types are.
2. What both sides share moves down: the repositories, their settings, the check of a repository and the protected paths to `internal/repositories`; the records of proposals and the rules for taking an item over to a place both can import. The two mixed files are split by side.
3. The reactions move to `internal/reactor`, with the interfaces `Tracker` and `CodeHost`. The tests that drive both sides go to a package of their own; left in one of the two they would tie it to the other again.
4. The figures of this ADR are measured again, and only then is the read side looked at once more.

Steps 1 and 2 are worth it without step 3. While step 3 runs, no other item should change the package.

## Consequences

- **The compiler keeps the border.** A new dependency between the API and the reactions is a visible import and fails a test.
- **Less is tested per change.** A change of only the reactions no longer runs the tests of the API and of the browser, and one of only the API not those of the reactions: 90 of the 160 commits above. How many minutes that saves is not measured, since the tests were not timed per side. `cmd/partition` depends on both and always runs, 7 to 10 minutes in the same runs.
- **A change of what is shared still tests everything.**
- **Names become public.** What crosses the border has to be exported and documented.
- **References move along:** the class diagram of `docs/architecture.md` with its test, the rules in `scripts/changed-paths.json`, `web/src/app/data/codes.spec.ts`, `docs/repocheck_test.go` and `docs/handover_test.go` read files of the package by path.
- Step 3 is a large move. Open pull requests that change the reactions conflict with it.

## Alternatives

| Option | For | Against |
| :-- | :-- | :-- |
| **Reactions out** (chosen) | few names cross; only a fifth of the changes touch both sides; the larger part leaves | the shared part has to move first |
| **Read side out first** | reads only, so a fault is harmless | 94 names cross, 35 of them fields of one struct; a third of the changes of the API touch both sides; the reactions, two thirds of the code, stay |
| **Full cut** into API, read side, reactions and a package per kind of reaction | the smallest packages | all of the above at once; the reactions share the `Reactor` as the read side shares the `Server` |
| **No cut**, files by subject only (#902) | nothing moves | the border stays a convention, and every change runs every test |
| **Several programs** | borders that no import crosses | the API and the reactions share the database, the settings and a release; the borders between machines exist already, with the worker protocol |
