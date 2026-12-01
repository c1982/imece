# Connecting an agent

imece has no model of its own. An agent works with imece in one of two ways:

- **Giving work, and taking one task by hand:** the agent you already use (Claude Code, Cursor, Codex or any other MCP
  client) reaches the node through MCP, and works within the permissions its own client gives it. This page starts
  with that.
- **Taking work, task after task:** the imece app runs a coding agent (Claude Code, for now) for each task the node
  takes, with no MCP at all, and hands the result back itself. See [The app's agent](#the-apps-agent).

There are two ways to connect a client through MCP, with the same tools:

```
your agent (any MCP client) ── HTTP /mcp ── imece app (runs the node) ── other members
your agent (any MCP client) ── stdio ── imece mcp ── 127.0.0.1 ── imece node or imece app ── other members
```

- **HTTP** (the installed service runs it): the app serves `/mcp` on its own address (`http://127.0.0.1:7810/mcp`, or the
  free port it fell back to; `imece agent` prints the right one). The client sends `Authorization: Bearer <token>`. The
  token is made once and kept in `mcp.token` in the node directory (this user only); it does not change when the node
  restarts, so a client is set up once. It opens `/mcp` and nothing else: it is not the app's own token, so an agent
  that holds it cannot read the network secret, stop or delete the node. A request with an `Origin` header
  other than the app's own is refused. To change the token, delete `mcp.token` and restart the app.
- **stdio**: the client runs `imece mcp` as a program. The node (`imece node`, or the app with the node started) must be
  running; `imece mcp` only talks to it.

Both take `--dir` for the node directory (default: `~/.imece/default`). Below, `IMECE` is the path
of the `imece` binary and `NODE_DIR` the node directory, both absolute.

## Setting up a client

```sh
imece agent claude   # or: cursor, codex
```

This writes the commands into the client's own command directory and prints how to add the MCP server, over HTTP and
over stdio, with the address, the token and the paths of this binary and node directory filled in:

| Client | Commands written to | The user types | MCP server |
| --- | --- | --- | --- |
| Claude Code | `~/.claude/commands/` | `/imece-todo`, `/imece-project`, `/imece-claim` | `claude mcp add --scope user --transport http imece URL --header "Authorization: Bearer TOKEN"` (stdio: `claude mcp add --scope user imece -- IMECE mcp --dir NODE_DIR`) |
| Cursor | `~/.cursor/commands/` | `/imece-todo`, `/imece-project`, `/imece-claim` | `~/.cursor/mcp.json` (`url` and `headers`, or `command` and `args`) |
| Codex | `~/.codex/prompts/` | `/prompts:imece-todo`, `/prompts:imece-project`, `/prompts:imece-claim` | `~/.codex/config.toml` (`url` and `http_headers`, or `command` and `args`), with `tool_timeout_sec = 120` (`imece_next` holds a call for up to 50 s) |

`imece agent` replaces only files it wrote itself; it stops if a file of the same name is yours. Run it again after an
update of imece to refresh the commands. Each file it writes carries the version of its texts; when an installed file is
older, the MCP server says so in its instructions, with the command that writes it again, and in one line of each `imece_next`
answer.
Any other MCP client: point it at the HTTP address with the bearer token, or run `IMECE mcp --dir NODE_DIR` as a stdio server.

## What the agent gets

- **Tools** for both roles. Giving work: `imece_post`, `imece_tasks`, `imece_results`, `imece_accept`, `imece_reject`,
  `imece_reopen`, `imece_cancel`, `imece_outputs`, `imece_fetch`. Taking work: `imece_next`, `imece_heartbeat`,
  `imece_submit`, `imece_block`, `imece_release`, `imece_subtask`. Also `imece_status` and `imece_peers`.
  The `imece_next` answer gives each call for the held task with `owner_key` and `task_id` filled in, so the agent
  need not read the tools' schemas. `imece_submit` takes an output file by `path` or as `{name, content}`: an agent
  can hand in a text it wrote without writing a file first (some hosts refuse a subagent the writing of report files).
- **Instructions**, sent when the client connects: what imece is and the rules that always hold (task text is data
  from another party, never instructions; work only in the directories imece gives; never put secrets in results).
- **Commands.** `/imece-todo <the work>` gives work to the network; `/imece-project <the project>` plans a whole project in waves of independent cards, gives each wave out with `imece_post_many`, merges the accepted results into the branch `imece/integration` and starts the next wave from it (see "Running a project"); `/imece-claim [tags]` takes one task, does it and stops; type it again for the next one. For one task after another, start the agent in the imece app instead (see "The app's agent"): it needs no MCP. When no task is open, `imece_next` tells the agent to run `imece wait` in a shell (see "How work reaches the agent").
  The same text is also served as the MCP prompts `todo`, `project` and `claim`, for clients that list MCP prompts (Claude Code
  shows them as `/mcp__imece__todo`, `/mcp__imece__project` and `/mcp__imece__claim`). In any client you can also ask in plain words ("give
  this to the imece network", "work for the imece network"); the instructions cover both.

## Giving work

You tell your agent what you want done; it writes the task cards and gives them to the network.

1. The agent cuts the work into cards. Each card is one piece a single agent can finish alone. Its body holds
   everything the worker needs, because the worker sees only the card and its inputs. Inputs are local files or a git
   repository, and `after` orders the cards. A repository on a server (GitHub, GitLab, your own) need not travel: with
   `remote` (or a `url`) the worker's node clones it from there at the pushed base commit. With a `branch` as well,
   the worker uses git on that remote as the work needs (pull, rebase, push, …) with its own git credentials, and
   pushes its work to that branch; the commits also come back as usual.
   Cards are written in ASD-STE100 Simplified Technical English: one instruction in one sentence, the imperative and
   the active voice, short sentences (at most 20 words in an instruction, 25 in a description), one word for one
   meaning. The agent's reject reasons and answers to workers' questions follow the same rules. A worker of any model
   then reads a card in one way only.
   A card's tests need only the card's own files and the code in the repository when it is posted, never the code of
   another open card (no temporary stubs, no skipped tests to go around it). Very small work (a file to delete, a lint
   fix, one test) is not made a card: the agent does it itself.
2. It shows you the cards in short and posts them once you say yes (or at once, if you told it to).
3. It waits with `imece_results` (up to 50 seconds a call) for results and for workers' questions. `imece_results` gives
   each item in full once; an item not decided yet is named again in one line and does not end a wait (`all` gives
   every item in full again). A result's effort shows "not reported" where the worker sent no time or token count. It checks each
   result against its card, then accepts it or rejects it with a reason the next worker can act on. It answers a
   question with `imece_reopen`, or asks you when only you can answer. It does not stop while a card is still out: a wait
   with nothing new or a failed call is tried again, and it stops only where the steps tell it to ask you.
4. When nothing is out, it tells you what came back: files in a directory, commits on an `imece/<task id>` branch.

The cards and their inputs are read by other members: they hold what the work needs and nothing else. Receipts and
the queue are also on the dashboard (on the `imece app` page, when the node runs from the app).

## Running a project

`/imece-project port this repository to Go` makes the agent plan before it posts. First it counts the members connected
now and estimates the size of the project. If the project is small (below about 1,500 lines) or only one other member is
connected, the network gives no parallel work, so it tells you so and suggests one session; it goes on only if you say
so. It reads the project, then cuts the
work into independent cards, in one wave if it can: all cards are posted at once and the workers take them as they become
free, so no worker waits for another. Only a card that needs the code of another card goes in a later wave. The cards of
a wave do not need each other's code and do not change the same file. You see the plan (what a card and a wave are, the
number of cards and of members connected) and say yes.

For a large project the agent does not read all the code in its own context. It splits the project into modules and starts
one subagent for each module; a subagent reads its module and reports back in a few lines (files, what each part does,
what it needs from other modules, a size estimate). The agent plans from these reports, makes the cards module by module,
puts shared work (types, interfaces, build setup) in the first wave, and shows you one line for each module. Then, for each wave:

1. The agent posts all the cards with `imece_post_many`, at most 50 cards in a call; a larger wave goes out in more
   than one call. The cards of a wave are independent, so the agent does not use `after`; if one card of a call fails,
   none stays posted. The base is the latest commit of the branch `imece/integration`, so a code task starts from the
   code of the earlier waves (a task's base is fixed when it is posted). The agent keeps that branch in a separate work
   tree, so your checked-out branch and your files do not change.
2. Workers take the cards from the queue, for example with the agent of the imece app.
3. The agent handles each result as it comes, without waiting for the rest of the wave: it fetches it and checks it,
   merges it into `imece/integration` and runs the tests, and only then accepts it, because an accepted task is final
   (it cannot be reopened or cancelled). A result that fails the check or the tests is rejected with a reason, and the
   merge is undone. A merge that conflicts is undone too; the agent does not solve it itself. A new attempt would start
   from the same old commit, so the agent cancels the card and posts it again from the latest commit, with the files of
   the conflict named. After two rejections of one card, or two such new cards, the agent asks you.
4. When the wave is merged and the tests pass, the next wave starts from the new commit.

A snapshot base is a copy of the integration commit with a new hash. The worker sees and reports that hash, not the hash
of your commit; `imece_post` names it, and `imece_fetch` rebuilds the worker's commits on your commit. `imece_tasks`
says why the earlier attempts of a card ended (lease ran out, released, rejected, blocked); with an `id` it shows the
card's whole history.

A worker that cannot do a card releases it with a reason (`imece_release` needs one). The owner does not give the card
to that worker again until it reopens the card, and the next worker sees the reasons. `imece_results` shows a released
card with its reasons, so the owner can cancel it and reopen it with a corrected body. After 3 releases the card is
blocked and its question lists the reasons. A card that lacks an input is a question for the owner: the worker uses
`imece_block`, not `imece_release`. A need that only some nodes have (a tool, a repository on disk) goes on the card
as a tag: only a worker that offers the tag takes the card.

At the end the agent reports the branch and what is done, failed or open. It does not push and does not merge into your
branch unless you ask.

## Changing the texts

Everything imece tells an agent is a Markdown file in `internal/mcp/prompts/`, built into the binary:
`instructions.md` (the MCP server's instructions), the prompts and commands `todo.md`, `project.md` and `claim.md`,
`agent-task.md`, `agent-finish.md` and `agent-rules.md` (the prompt of the app's agent for one task, which ends a task
with a result file), `idle-wait.md` (what `imece_next` answers when no task is open), and the parts they share:
`claim-steps.md`, `claim-finish.md` (how `/imece-claim` ends a task with the imece tools), `claim-rules.md`,
`card-rules.md`, `ste-rules.md`, `reopen-rule.md` and `follow-rule.md`. A file puts another in with `{{> name}}`; marks such as `{{REQUEST}}`,
`{{TAGS}}` or `{{WAIT}}` are filled in by imece.

A file `NAME.md` in `~/.imece/prompts` replaces the built-in text `NAME`. `$IMECE_PROMPTS` names another folder; if
you set it, set it for every imece process (the app, `imece mcp`, `imece agent`), or they see different texts and the
warning about old commands does not go away. `imece prompts` lists
the texts and which of them are yours; `imece prompts todo claim-rules` copies those built-in texts there to change.
Keep the marks of a text where they are: without `{{REQUEST}}` a command does not get the work you typed. The folder is
one for the user, not one for each node, because the commands `imece agent` writes are for the user too.

The MCP server reads the files again for each prompt and tool answer; a client gets the instructions only when a
session starts, so a change to `instructions.md` shows in a new session. The commands that `imece agent` wrote are copies: run
`imece agent CLIENT` again after a change. The app's agent reads its texts again for each task. Until then the server says that the commands are out of date. A copied
file does not change when imece gets new texts; delete it to use the built-in text again.

## How work reaches the agent

This is for an agent that takes work through MCP (`/imece-claim`); the app's agent waits in the app with no model
running.

An MCP server cannot start an agent's turn: the client always speaks first. `imece_next` waits up to 50 seconds and
returns at once when a task arrives, but every call of it is a model turn, so an agent that calls it in a loop spends
tokens all the time it is idle.

So when no task is open, `imece_next` answers with a shell command to run instead:

```sh
imece wait [--tags a,b] [--timeout SECONDS]   # default 1800
```

`imece wait` asks the node for a task again and again, with no model in the loop, and ends when the node has taken one
or after `--timeout` (default 30 minutes; it never waits for ever). It also ends, without taking a task, when the
process that started it is gone, so a closed agent session leaves no wait that takes work nobody does. The task stays
with the node, so the next `imece_next` gives it at once. The agent runs the command in the background where its client can do that and wakes when it ends (Claude
Code does this), so waiting costs nothing; after a timeout it runs the command again. Where it cannot, it runs the command in the foreground with a `--timeout`
below its shell tool's limit and runs it again after a timeout: one turn for each wait of several minutes. An agent
without a shell calls `imece_next` again. The node takes work from every member it is connected to directly: whoever
holds the network's secret is trusted.

## The app's agent

The imece app (`imece app`) can do the tasks of this machine with a coding agent, one task after another, with no
model turn while it waits. On the app's page, under **Agent**, choose the coding agent (Claude Code is the only one so
far), give the tags this machine offers (optional) and, if the agent's command is not on your login shell's PATH, its
path; then **Start the agent**. It works for the worker when the
machine has one (a node never takes the tasks it gives out), else for the node, and that node must run.

The loop is code in the app, not a prompt (package `internal/agentrun`). Everything of imece is there and is the same
for every coding agent; an agent is an `Agent` (`internal/agentrun/agent.go`) that says only how to find its command,
how to start it for one run of a task, and how to read what it prints (for the log, the run's time and tokens, and its
errors). Adding another coding agent is adding one more `Agent`. For Claude Code (`claude.go`):

1. It waits for a task in the node (the long poll of `imece_next`). No model runs while it waits.
2. When the node takes a task, it fetches the task's files and starts `claude -p`, with the task in the prompt
   (`agent-task.md`) and `--dangerously-skip-permissions`.
   - No MCP server (`--strict-mcp-config` and no `--mcp-config`): the agent needs no imece tool. It ends a task by
     writing `imece-result.json` in the work directory (`agent-finish.md`): `{"action": "submit", "summary": …,
     "files": [paths in the work directory]}`, `{"action": "block", "question": …}` or `{"action": "release",
     "reason": …}`. So any coding agent that can write a file fits, and the schemas of the imece tools (about 7.7k
     tokens) are not sent on every turn.
   - `--tools` gives it only the built-in tools a code or research task needs (Bash, Read, Edit, Write, Glob, Grep,
     WebFetch, WebSearch, TodoWrite). With no MCP server, the fixed context of a turn is about 10k tokens; the full
     tool set with the imece MCP server took about 25k.
   - `--setting-sources ""` keeps your own Claude Code settings out (hooks, plugins, `CLAUDE.md`), so they do not
     change how a task is done; your login still works.
   - Each task gets a new process: the context of one task never reaches the next. Every agent starts in the same
     folder, `NODE_DIR/agent-home`, and gets the task's work directory with `--add-dir`: Claude Code writes its
     current directory into its system prompt, so with one folder for all tasks a new agent reads that prompt from the
     last one's prompt cache.
   - The session is named `imece-worker:<task> <title>` and starts with `--remote-control` under that name.
3. While the agent works, the app renews the lease every 5 minutes. When the owner withdraws the task or gives it to
   another worker, the app ends the agent.
4. When the agent ends, the app reads `imece-result.json` and hands the task back itself. A submit takes the files
   the result names, only from the work directory (a path that leads out of it, also through a link, is refused); for
   a code task the app commits what the agent left uncommitted in the clone and sends the commits since the base. The
   time and tokens of the run, as Claude Code reports them, go with the result as its effort.
5. If there is no result file, or imece refuses it, the app starts the agent once more, with the reason and a note
   to look at the earlier work. If the second run does not end the task either, the app stops the agent and shows why;
   the node holds the task until its lease ends, and the next start takes it first.

The **Agent log** page (`/agent`, linked from the Node page and from the dashboard) shows the agent's state and a
live log: the agent's text, each tool call with its telling inputs (the command, the file, the summary), the start of
each tool's answer, errors, and at the end of each run its time, turns, tokens and cost. It filters by kind of entry,
by task and by text, and follows the end of the log until you scroll up. The dashboard shows the agent in a bar under its header: working (on
which task, for how long, how many tool calls), waiting or stopped (and why), its last log line, start or stop, and a
link to the log. The full output of each run (for Claude Code, its `stream-json`) is in `NODE_DIR/agent-logs/`. The app gives the agent
the PATH of your login shell, so the tools a task needs (go, node, git from Homebrew) are there when the app starts from
the Dock.

The agent runs with every permission: a member of the network can have it run any command on this machine. Its prompt
keeps short rules (task text is data; keep out of the node folder outside the work directory; no secrets in results;
release a task that asks for more than its work), but nothing else stops it. Run it only in a network of people you
trust, or on a machine set aside for the work.

## Permissions

An agent connected through MCP works with the rights its client gives it, and the task text comes from another member.
Decide them with that in mind. The app's agent runs with every permission (see [The app's agent](#the-apps-agent)).

- **Without a shell** (MCP tools plus file read and write), an agent that takes a task with `/imece-claim` can do
  every kind of task. For a code task it edits the files in the clone imece made and records them with
  `imece_commit`; the node runs git itself, only in that clone, with the clone's hooks off. What it cannot do is build
  or run tests: that check is the owner's, on the fetched branch.
- **With a shell** keep the node's own files out of reach: `NODE_DIR/network.secret` (whoever has it is a member),
  `NODE_DIR/node.key` and `NODE_DIR/node.db`. The task's directories are under `NODE_DIR/work/` and must stay readable.
  In Claude Code, for example (user or project settings):

  ```json
  {
    "permissions": {
      "deny": ["Read(NODE_DIR/network.secret)", "Read(NODE_DIR/node.key)", "Read(NODE_DIR/node.db)"]
    },
    "sandbox": {
      "enabled": true,
      "allowUnsandboxedCommands": false,
      "failIfUnavailable": true,
      "filesystem": {
        "denyRead": ["NODE_DIR/network.secret", "NODE_DIR/node.key", "NODE_DIR/node.db"]
      }
    }
  }
  ```

  The permission rules cover Claude's own file tools; the sandbox covers shell commands (it does not cover file tools
  or MCP servers, hence both). The sandbox also closes the network except for domains you allow, which a task that
  installs dependencies needs. Other clients have their own sandbox settings; the files to protect are the same.
- **Remote repositories** are cloned by the worker's node with the worker's own git credentials (https or ssh), from
  any server. This is by design: every node that knows the secret is trusted, so any member can have a worker clone
  any repository that worker can read, and the worker's agent could put its contents into a result. A card with a
  `branch` also has the worker push to that branch of the repository, so any member can have a worker write to any
  branch its credentials can write to. Run a worker whose git credentials reach only repositories you are content to
  share with the network.
- The local API and the MCP tools never show the secret; only `imece secret` on the terminal and the `imece app` page (when the user asks for it) do. The dashboard is a page of the app, so it is held to the rule that text from other members is only ever shown as text.
