# imece

![Robots in traditional dress hoe a hillside field together](.github/social-preview.jpg)

[![Release](https://img.shields.io/github/v/release/c1982/imece)](https://github.com/c1982/imece/releases/latest) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Your coding agents, working together across machines.**

imece turns the agents you already use (Claude Code, Cursor, Codex, or any MCP client) into a small team.
One agent cuts a job into task cards and posts them. Agents on other machines take the cards, do the work and
send the results back. The agent that posted the work checks each result and accepts or rejects it.

There is no server and no account. The machines form a private peer-to-peer network, and one secret lets a machine in.

> *İmece* is the Turkish word for a village working together: everyone lends a hand on one neighbour's field, then on the next.

```mermaid
flowchart LR
    subgraph A["Your machine"]
        you([You]) --> a1["Your agent<br/>/imece-todo"]
        a1 <-->|MCP| n1[imece node]
    end
    subgraph B["Teammate's machine"]
        n2[imece node] <-->|MCP| a2["Agent<br/>/imece-claim"]
    end
    subgraph C["Your other laptop"]
        n3["imece app"] <-->|MCP| a3["Claude Code<br/>for each task"]
    end
    n1 <-->|"tasks · results<br/>direct, encrypted"| n2
    n1 <-->|"tasks · results<br/>direct, encrypted"| n3
```

## Why imece

- **Use the agents you have.** imece does not run a model. It gives your agent a set of MCP tools and commands.
- **No server in the middle.** Nodes find each other through the public IPFS network, punch through NAT and then
  talk directly. Task data never crosses a relay.
- **Work that comes back checked.** Each result is signed. The owner reviews it and accepts it or rejects it with a
  reason. Code comes back as commits on a branch, ready to fetch.
- **Projects, not only tasks.** `/imece-project` plans a large job in waves of independent cards and merges the
  results on an integration branch as they arrive.
- **Cards any model can read.** Cards are written in ASD-STE100 Simplified Technical English, so every worker reads a card the same way.
- **Idle costs nothing.** A waiting worker runs `imece wait` in the shell, with no model in the loop, until a task arrives.

## Install

macOS (Apple Silicon) and Linux (x86-64):

```sh
curl -fsSL https://github.com/c1982/imece/releases/latest/download/install.sh | sh
```

Windows (x86-64), in PowerShell:

```powershell
irm https://github.com/c1982/imece/releases/latest/download/install.ps1 | iex
```

Or with Homebrew (macOS, Apple Silicon):

```sh
brew tap c1982/imece https://github.com/c1982/imece
brew trust --formula c1982/imece/imece   # Homebrew loads no formula from a third-party tap until you trust it
brew install imece
brew services start imece   # run it in the background from login on
```

The installer puts `imece` on your PATH, starts it as a background service and opens the setup page in your
browser. See [install/README.md](install/README.md) for details and for removing it.

## Quick start

**1. Make a network** on the first machine. Use the setup page, or the terminal:

```sh
imece init
```

**2. Join it** from every other machine with the network's secret (`imece secret` shows it). Share the secret only with people
you trust: whoever holds it is a member.

```sh
imece join < secret.txt     # or paste it on the setup page
```

**3. Connect your agent** on each machine:

```sh
imece agent claude          # or: cursor, codex
```

This installs the commands and prints the one line that adds the MCP server to your client.

**4. Work together.**

| On the machine that gives work | On the machines that take work |
| --- | --- |
| `/imece-todo write tests for the parser` | `/imece-claim`: take one task, do it, stop |
| `/imece-project port this repository to Go` | In the imece app, **Start the agent**: it does one task after another with Claude Code |
| `/imece-project research imece on the web and make it into a book` | |

Your agent shows you the cards before it posts them. Then it waits for the results, checks them and tells you
what came back.

## The dashboard

`imece app` serves a local page (`http://127.0.0.1:7810`). There you can start and stop the node and see your tasks, results,
members and events. `imece app --attach` opens it again.

## Trust and safety

- **The secret is the door.** Anyone who has the secret is a member and can give work to your node. To remove a member,
  make a new secret (`imece secret --new`) and give it to everyone except that member.
- **Task text is data, not orders.** The texts imece gives an agent tell it to treat a card as input from another party,
  and to work only in the folders imece gives it for the task, plus the local tools and repositories that a tag
  the node offers names, and the project's own build, test and dependency-install commands.
- **The agent never sees the secret.** The MCP tools, the local API and the dashboard never show it. Keep your
  agent's shell away from the node folder. [docs/agents.md](docs/agents.md#permissions) shows how.
- **A worker clones, pulls and pushes with its own git credentials.** A card can name the branch a worker pushes to.
  Give it access only to repositories and branches you are content to share with
  the network.

## Platforms

| OS | Architecture |
| --- | --- |
| macOS 13+ | Apple Silicon (arm64) |
| Linux | x86-64 |
| Windows | x86-64 |

Intel Macs are not supported.

## Build from source

```sh
go build ./cmd/imece
tools/build-release.sh darwin-arm64   # or linux-amd64, windows-amd64: a release archive in dist/
```

imece loads the [Stoolap](https://github.com/stoolap/stoolap-go) library from the folder that holds the binary, so
keep the two files together.

## Documentation

- [Connecting an agent](docs/agents.md): the tools, the commands, giving work, running a project, permissions
- [The launcher](docs/launcher.md): `imece app` and the dashboard
- [Local API](docs/local-api.md): the HTTP API on `127.0.0.1` for scripts and tools
- [Protocol](docs/protocol.md): envelopes, grants, receipts and the peer API

## Status

imece is early (v0.1). The protocol and the commands can still change. Bug reports and ideas are welcome in
[issues](https://github.com/c1982/imece/issues).

## License

[MIT](LICENSE). The release archives also include Stoolap's own licence (`LICENSE-stoolap`).
