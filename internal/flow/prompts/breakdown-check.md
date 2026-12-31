Check the issues proposed for a Feature of {repo}. This is {item}, a task on {base}. The proposals are below, after the Feature: check them yourself against it and the code at {base}.

{input}

{findings}

Look for these faults: a part of the Feature no issue and no sub-issue covers; an issue the Feature does not ask for, or that is done already or covered by a sub-issue; a criterion that cannot be tested; a `Touches:` or `Tests:` line that does not fit the code; a blocker that is missing or wrong; a size that is too small for the work.

Change nothing and push nothing, neither in the repository nor on GitHub. Answer `approve` when there is no fault, else `changes` with one finding per fault that names the part and says what to change. `commit` is the commit you read.
