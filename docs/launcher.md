# The launcher (`imece app`)

For people who do not use a terminal for setup. `imece app` opens a small page in the browser where you make a
network, join one with its secret, start and stop the node, show the secret, and change it. When the node runs, the page
links to the node's dashboard.

- It listens on `127.0.0.1` at port 7810 (`--port`), or at a free port when that is taken, with its own random token.
  The address without the token is a page that says how to get the token (`imece app --attach`). The token is only in the address the command
  prints and opens; it is not written to `local.json` and no MCP tool or local API call can read it. The Host header
  is checked as in the local API.
- It runs the node **in its own process**: closing `imece app` stops the node. A node already running from `imece node`
  is shown as "another program"; the page does not start a second one or change the secret, and has no dashboard for it
  (the dashboard needs the node to run from the app).
- **The dashboard is a page of the launcher**: `/dashboard`, linked as "Dashboard" in the menu and "Open the dashboard" on
  the node page, active while the app runs the node. It reads and writes through `/local/v1/...` on the launcher's own
  address, which hands each request to the node's local API in the same process (no proxy), under the launcher's token and
  the same Host check. The node's own local API on `127.0.0.1:7811` (with `local.json`) keeps working for the CLI and the MCP
  server.- Because the dashboard page shares the launcher's token, which can show the secret, both pages put text from other nodes
  in the page with text nodes only, under a Content Security Policy with no inline script or style. `assets_test.go` fails
  the build if a script builds markup or code from a string.
- It is the only web surface that shows the network secret, and only when the user presses "Show the secret" (or right
  after a secret is made). The state endpoint never holds it.
- **MCP over HTTP**: `POST /mcp` (Streamable HTTP without a stream; `GET` answers 405) serves the same tools as `imece mcp`,
  one session per client (`Mcp-Session-Id` from `initialize`). It has its own token, `mcp.token` in the node directory,
  made on first start and kept; it is not the launcher's token and opens only `/mcp`. The Host check applies, and an
  `Origin` header must be the launcher's own. With the node down a tool tells the agent to ask the user to start it on the
  page. See [agents.md](agents.md).
- As a service (`imece app --no-open --start`) it starts the node at once when the machine has one. `imece app --attach` opens the page of the launcher that runs, waiting up to 20 seconds for it, and never starts one. `install/` uses both.
- Same code on macOS, Windows and Linux: no cgo, no window toolkit. It uses `--dir` / `$IMECE_DIR` like the other commands.

Endpoints, all under `/launcher/v1` with `Authorization: Bearer <token>`:

| Method and path | Body | Answer |
| --- | --- | --- |
| `GET /state` | | `{dir, configured, network, running, elsewhere, dashboard, last_error, default_name}` |
| `POST /init` | `{name, port?}` | `{secret, network}`; `409` if the machine has a node |
| `POST /join` | `{name, port?, secret}` | `{network}`; `400` for a bad secret, `409` if the machine has a node |
| `POST /start` | | state; `409` if there is no node, it already runs, or another process runs it |
| `POST /stop` | | state |
| `GET /secret` | | `{secret, network}` |
| `POST /secret/new` | | `{secret, network}`; `409` while a node runs |
| `POST /secret/set` | `{secret}` | `{network}`; `409` while a node runs |
| `POST /delete` | `{network}` | state; deletes this machine's node (key, secret, queue, files; `launcher.json`, `mcp.token` and `node.lock` stay). `400` if `network` is not the node's id, `409` while a node runs or when there is none |

A node runs (`running`, or `elsewhere` for another process) while a program holds the lock on `node.lock` in its folder.
The operating system drops that lock when the program ends, also when it crashes or is killed, so a `local.json` that a
killed node left behind does not stop `POST /start`, a secret change or a delete.
