<div align="center">

<img src="docs/img/logo.svg" width="110" alt="">

# Chopper

**A context doctor for Claude Code sessions: see what fills the context, and cut out what went wrong.**

[![Tests](https://github.com/otherland223/chopper/actions/workflows/tests.yml/badge.svg)](https://github.com/otherland223/chopper/actions/workflows/tests.yml)
[![Release](https://img.shields.io/github/v/release/otherland223/chopper)](https://github.com/otherland223/chopper/releases)
[![Requirements](https://github.com/otherland223/chopper/actions/workflows/requirements.yml/badge.svg)](https://otherland223.github.io/chopper/requirements/)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue)](LICENSE)

</div>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/view-dark.png">
  <img src="docs/img/view.png" alt="A session as a strip of seven blocks, one for each turn, as wide as its share of the context. Two large turns about a wrong idea are lifted out. They are 70 thousand of 107 thousand tokens.">
</picture>

<div align="center">

The sessions in this picture are invented. [Try the idea on the start page](https://otherland223.github.io/chopper/)

</div>

## What problem it solves

The context is everything that Claude reads again with each request. A turn is one prompt with everything that followed it. A long session holds much that is worth keeping, and one or two turns that led nowhere. Those turns stay in the context, cost tokens with each request, and pull later answers back to the wrong idea.

- `/compact` replaces most of the session with a summary, also parts that should stay exact.
- `/rewind` goes back to a point, or summarises everything before or after it. It cannot take out only the middle.
- Chopper takes out single turns, a topic, or only the output of tools. Everything else that Claude still reads stays word for word, except its hidden thinking after the cut.

**The original session is never changed.** Chopper writes a copy with a new ID, and `claude --resume` continues it. The largest weakness: the file format of Claude Code is not documented, so a new version can break Chopper. It was tried with version 2.1.358, on Linux only, and it warns when a session is from a newer version.

## Try it

You need [Go](https://go.dev/dl/) 1.26 or newer and Python 3. These commands build Chopper and open it with invented sessions, without an account:

```sh
git clone https://github.com/otherland223/chopper && cd chopper
go build
python3 demo/make.py /tmp/chopper-demo
CLAUDE_CONFIG_DIR=/tmp/chopper-demo ./chopper
```

The view opens in the browser.

For your own sessions, install it and add the skill for Claude Code. `~/go/bin` must be in your `PATH`:

```sh
go install github.com/otherland223/chopper@latest
mkdir -p ~/.claude/skills/chopper && chopper skill > ~/.claude/skills/chopper/SKILL.md
```

## Two ways to use it

**Let Claude find it.** Type `/chopper the GraphQL idea led nowhere` in the session. Claude knows what went wrong, proposes the turns with a reason for each, and waits for your yes. Chopper then writes the copy, and `/resume` with the new ID continues it in the same window.

**Choose by hand.** Start `chopper`, click the turns in the browser, and see how much is left before anything is written.

Either way Claude does not have to read the session file, and the cut is made by the same tested steps.

## What it can do

- **Show the context.** Each turn is a block, as wide as its share. The colours say what is in it: your text, answers of Claude, output of tools, messages from other sessions and background tasks, summaries, and what Claude Code adds itself.
- **Cut whole turns,** marked by hand or found by a word.
- **Cut only the output of tools.** The question, the call and the answer stay. A short note takes the place of the output.
- **Group turns by topic.** This button sends the first 160 characters of each prompt and 300 of the last answer to Claude Haiku, through the `claude` program and your account. Nothing else in Chopper uses the network.

All of this also works without a browser, and answers in JSON with `--json`:

```sh
chopper list                               # sessions, the newest first
chopper show 4f19c2                        # turns and their size
chopper show 4f19c2 --find GraphQL         # only the turns with this word
chopper topics 4f19c2                      # turns by topic
chopper cut 4f19c2 --turns 3,5-7 --outputs 9 --dry-run
```

## How it works

A session is a file with one JSON object in each line, and each row names the row before it. Chopper removes the rows of a turn and connects the row after the gap to the row before it. The part before the last compaction (`/compact`, or automatic) is not shown and not copied, because Claude does not read it any more. Rows that describe the computer, the rules and the tools stay when their turn is cut, because Claude Code sends them only once. The copy also gets a lower token count, because Claude Code reads that count to decide when a session is full.

The view runs at `127.0.0.1` and needs a random key, so other computers and other web pages cannot read the sessions.

## Others

Several small tools do similar work. The table uses their descriptions from 2026-12-30. The tools were not run.

| Tool | What it does better | What Chopper does instead |
|---|---|---|
| [Excise](https://github.com/SuperMarioYL/excise) | Warns when a later turn depends on a cut one, and also works with Cursor | Writes a copy, does not edit the session itself |
| [ContextSpectre](https://github.com/ppiankov/contextspectre) | Shows costs, has undo | Lets Claude propose the turns |
| [Cozempic](https://github.com/Ruya-AI/cozempic) | Prunes automatically | Asks before anything is cut |

If the wrong turn is the newest one, use `/rewind`.

## Limits

- Only sessions of Claude Code.
- Token numbers for turns are estimates (four characters are one token). The total comes from the API and also counts what is not in the file, such as the descriptions of tools. In a new copy it is an estimate until the next request.
- The copy does not have the turns before the last compaction. They stay in the original.
- Later turns can still mention what was cut. Search for a word to find them.
- The summary of a compaction can be cut only as a whole.
- Files that Claude changed in a cut turn stay changed. `/rewind` cannot restore files in the copy.
- Claude loses its hidden thinking after the first cut, because the API refuses thinking when something before it has changed.
- The first request of a copy costs more, because the prompt cache is valid only up to the first cut.
- Chopper refuses a session when a row is missing, or when you went back to before the last compaction.
- A cut is not a safe way to delete a secret: the original file still has it.

## How it was made

Claude wrote the code, the tests and this text. The maintainer set the goal and decides what is published. The logo is from an image model.

[Requirements](https://otherland223.github.io/chopper/requirements/) · [MIT licence](LICENSE) · [Changes](CHANGELOG.md) · [Security](SECURITY.md)
