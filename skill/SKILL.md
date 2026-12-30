---
name: chopper
description: Cleans up the context of this session. Finds turns that went in a wrong direction, proposes them to the user, and writes a copy of the session without them. Use when the user types /chopper, or asks to remove, forget or cut a topic, a detour or some turns from the context without compacting everything.
---

# Chopper

You know which part of this conversation went wrong. The program `chopper` cuts it out of a copy of the session. The original is never changed.

1. Run `chopper show current`. It lists the turns with their number, their size and the size of their tool output. Turns before the last compaction are not listed, because they are no longer in the context.
2. Choose what to propose:
   - Whole turns for a detour whose result is not used later. If a later turn depends on it, say so, and prefer to keep it.
   - Only the tool output for turns whose answer is still useful, but whose files or logs are not.
   - If you are not sure what a turn is about, look at it with `chopper show current --turn 5`.
3. Try it with `chopper cut current --turns 3,4 --outputs 6 --dry-run`.
4. Show the user a short table: turn, what it was about, why it can go, tokens. Name later turns that still mention the topic. Say that files changed in these turns stay changed. Then ask, and stop. Never cut without a clear yes to this list.
5. After the yes, run `chopper show current` again, because the conversation has grown. Add every turn from the request to clean up until now to `--turns`, so that the copy does not begin with a talk about its own cleaning. Then run the command without `--dry-run`.
6. Give the user the line `/resume ID` with the new ID. They type it themselves, because you cannot switch the session. If `chopper` prints a warning, pass it on.

If the detour is the newest part of the conversation, tell the user that `/rewind` is simpler and keeps the cache.
