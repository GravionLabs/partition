## A bug fix shows its reproduction

This issue is a bug fix. Before you change the code, write a test that fails because of the bug, run it and see it fail. Then fix the bug and see the same test pass.

Add the field `reproduction` to your result object, also when the shape you were given elsewhere does not name it:

`{"test": "<name of the test>", "command": "<command that runs only this test>", "failure": "<the failing line of its output without the fix>"}`

When the bug cannot be shown by a test, give instead:

`{"no_test": "<why the bug cannot be shown by a test>"}`

Every value is one string. Name what you saw: a session that reviews your work runs the test without your fix. A result without this field is not enough, and one more session is started to get it.
