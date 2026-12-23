# Judges the report of a candidate run: per issue what was expected and what
# happened, and ok when all three were merged in the expected way. It takes
# $repo, the numbers $one, $two and $three, and $pushed, 1 when the change that
# conflicts with the third was pushed.
def found($n):
  [.items[]? | select((.repo | ascii_downcase) == ($repo | ascii_downcase) and .number == $n)] | first;
def happened:
  "\(.outcome), \(.review_rounds) review rounds, \(.sessions.fix // 0) fix sessions, \(.conflicts) conflicts"
  + (if .handover_reason then ", handover: \(.handover_reason)" else "" end);
def judge($n; $expected; met):
  found($n) as $item
  | if $item == null then
      {ok: false, line: "FAIL #\($n): expected \($expected); happened: it was not accepted"}
    else
      ($item | .outcome == "merged" and met) as $ok
      | {ok: $ok, line: "\(if $ok then "ok  " else "FAIL" end) #\($n): expected \($expected); happened: \($item | happened)"}
    end;
[
  judge($one; "merged at once"; .review_rounds == 1 and (.sessions.fix // 0) == 0 and .conflicts == 0),
  judge($two; "sent back by a review, then merged"; .review_rounds >= 2 and (.sessions.fix // 0) > .conflicts),
  judge($three; "a conflict with the base, solved, then merged"; .conflicts >= 1 and $pushed == 1)
]
| {ok: all(.[]; .ok), lines: [.[].line]}
