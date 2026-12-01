No task is available right now (waited up to {{SECONDS}} s). If you can run shell commands, do not call imece_next again in a loop: each call costs tokens.
Run this command. It waits without using tokens. It ends when this node has taken a task, or after 30 minutes with no task:
  {{WAIT}}
- If your shell tool can run it in the background and tell you when it ends, run it so and end your turn. When it ends with no task, run it again.
- Otherwise run it in the foreground with --timeout 170: a host can move a longer command to the background. When it ends with no task, run it again.
When it ends with a task, call imece_next: it gives you that task at once.
If you cannot run shell commands, call imece_next again with wait_seconds 50: only in this case is that the way to wait.
