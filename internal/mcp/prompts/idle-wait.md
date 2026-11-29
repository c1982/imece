No task is available right now (waited up to {{SECONDS}} s). Do not call imece_next again in a loop: each call costs tokens.
If you can run shell commands, run this command. It waits without using tokens. It ends when this node has taken a task, or after 30 minutes with no task:
  {{WAIT}}
- If your shell tool can run it in the background and tell you when it ends, run it so and end your turn. When it ends with no task, run it again.
- Otherwise run it in the foreground with --timeout set to the longest time your shell tool waits (for example 540). When it ends with no task, run it again.
When it ends with a task, call imece_next: it gives you that task at once.
If you cannot run shell commands, call imece_next again.
