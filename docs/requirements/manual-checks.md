# Checks by hand

These need a real Claude account, so they do not run on GitHub. Done on 2026-12-30 with Claude Code 2.1.358 on Linux.

| Requirement | What | Result |
|---|---|---|
| R-CUT-1 | Three turns, each with a code word. Turn 2 cut, then turns 1 and 3. The copy was resumed and asked for all code words. Claude Haiku 5.5, and turn 2 also with Claude Opus 5.6 and thinking. | Only the code words of the turns that were left were named |
| R-CUT-2 | A command with random output, only its output cut, resumed with Claude Opus 5.6. | Claude named the command and said that the output is not visible |
| R-CUT-5 | A session compacted with /compact, then two turns. The summary cut, then a turn. | Resumed, and only the parts that were left were known |
| R-CUT-5 | A copy of a real session with 4 compactions and about 134 thousand tokens, two turns cut. | Resumed, and the cut turns were not in the list of messages |
| R-FIND-2 | Topics of a real session with 5 turns, with Claude Haiku 5.5. | 4 topics in 6 seconds |
| R-CUT-8 | `/resume` with the ID of a copy, typed in a running session, Claude Haiku 5.5. | The window went on in the copy, and the cut code word was unknown |
| R-CUT-9 | Three turns with thinking, turn 2 cut, resumed with Claude Opus 5.6. | No thinking was refused, and the thinking of turn 1 stayed. Without this rule Claude Code reported "prefix_mismatch" for turn 3 |
| R-AGENT-2 | Three turns, one of them a detour. Claude Sonnet 5.6 with the skill was asked to clean up, and got a yes in the next message. | It proposed the detour with a reason and wrote nothing before the yes. The copy had the two other turns and no talk about the cleaning |
| R-CUT-10 | `CHOPPER_REAL=1 go test ./internal/session -run Real -v` on the 409 sessions of one computer, in memory. | 292 cuts without a missing parent or a result without its call, 1 session refused |
